package application

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rs/zerolog"

	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/modules/subtranslate/domain/lang"
	"seanime/internal/modules/subtranslate/domain/markers"
	"seanime/internal/modules/subtranslate/domain/translate"
)

// ChunkLine is one line of a chunk to translate.
type ChunkLine struct {
	ID      int
	Start   time.Duration
	End     time.Duration
	Speaker string
	Masked  markers.Masked
	// Break: a dialogue line that may be re-broken (no position or alignment of its own).
	Break bool
}

// ChunkInput is a chunk with its context: the translated pairs before it (or only their
// source, for a parallel slot) and the source lines after it.
type ChunkInput struct {
	Lines  []ChunkLine
	Before []ContextPair
	After  []string
}

// LineResult is the outcome for one line.
type LineResult struct {
	ID int
	// Text is the accepted translation with placeholders (the source on fallback).
	Text string
	// Final is the translation with the tags restored and, for dialogue, re-broken.
	Final string
	// Fallback: no rung of the retry ladder passed validation; the clients show the source
	// line semi-transparent.
	Fallback bool
	// WithoutInnerTags: accepted only after dropping the inner tags (the leading block kept).
	WithoutInnerTags bool
	// FirstIssues are the validation issues of the first answer (nil = passed).
	FirstIssues []string
}

// ChunkStats are the costs of a chunk.
type ChunkStats struct {
	Requests       int
	FailedRequests int
	RetriedLines   int
	Usage          Usage
}

func (s *ChunkStats) add(u Usage) {
	s.Requests++
	s.Usage.PromptTokens += u.PromptTokens
	s.Usage.CompletionTokens += u.CompletionTokens
	s.Usage.PromptMS += u.PromptMS
	s.Usage.PredictedMS += u.PredictedMS
	s.Usage.Wall += u.Wall
}

// ChunkTranslator translates the chunks of one job (one language pair, one model and preset).
// It is safe to use from several slots at once.
type ChunkTranslator struct {
	LLM      LLM
	Pair     lang.Pair
	Preset   translate.Preset
	Model    string
	Hint     translate.ModelHint
	Glossary []domain.GlossaryEntry
	Series   string
	Log      zerolog.Logger
	// DebugText allows subtitle text in the logs (development only); off, logs never contain
	// subtitle text.
	DebugText bool
	// ContextTokens is the model's context per request (llama-server's -c divided by -np; 8192 on
	// a 4 GB GPU). A batch whose prompt and answer wouldn't fit is split in halves.
	ContextTokens int

	seq atomic.Int64
}

// TranslateChunk translates every line of a chunk and returns one result per line in the same
// order. The ladder (plan §4.5, A3.7): the batch; again at the retry temperature with what was
// wrong; the failing lines in halves; one by one; one by one without inner tags; then the source
// line. It returns an error only when ctx ends or the server is unavailable: a broken answer
// never loses a line.
func (t *ChunkTranslator) TranslateChunk(ctx context.Context, in ChunkInput) ([]LineResult, ChunkStats, []domain.GlossaryProposal, error) {
	var st ChunkStats
	if len(in.Lines) == 0 {
		return nil, st, nil, nil
	}
	det := lang.NewDetector(t.Pair)
	texts := make([]string, 0, len(in.Lines)+len(in.Before)+len(in.After))
	for _, l := range in.Lines {
		texts = append(texts, markers.Plain(l.Masked.Text))
	}
	for _, b := range in.Before {
		texts = append(texts, markers.Plain(b.Src))
	}
	texts = append(texts, in.After...)
	glossary := domain.ForPrompt(t.Glossary, texts)
	names := domain.NamesForCheck(t.Glossary)
	system, err := translate.SystemPrompt(translate.PromptInput{
		Source: t.Pair.Source, Target: t.Pair.Target, MaxChars: t.Preset.MaxChars,
		HonorificsRule: translate.HonorificsRule(t.Preset.Honorifics, t.Pair.Target),
		Glossary:       glossary, Series: t.Series,
	})
	if err != nil {
		return nil, st, nil, err
	}
	ctxLines := map[string]bool{}
	for _, c := range in.Before {
		ctxLines[translate.Normalize(markers.Plain(c.Src))] = true
		if c.Tgt != "" {
			ctxLines[translate.Normalize(markers.Plain(c.Tgt))] = true
		}
	}
	for _, a := range in.After {
		ctxLines[translate.Normalize(markers.Plain(a))] = true
	}
	check := func(l ChunkLine, out string) []string {
		return translate.CheckLine(det, l.Masked, out, ctxLines, names)
	}

	// masks are the lines as finally sent (a line accepted without its inner tags restores
	// from its plain version); the caller's lines are never changed.
	masks := make([]markers.Masked, len(in.Lines))
	for i, l := range in.Lines {
		masks[i] = l.Masked
	}
	results := make([]LineResult, len(in.Lines))
	accepted := make([]bool, len(in.Lines))
	issues := make([][]string, len(in.Lines))
	for i, l := range in.Lines {
		results[i].ID = l.ID
	}
	var proposals []domain.GlossaryProposal
	pending := allIndexes(len(in.Lines))

	if !t.Hint.LineMode {
		// Rung 1 and 2: the whole batch, then again with the issues.
		for attempt := 0; attempt < 2 && len(pending) > 0; attempt++ {
			temp := t.Preset.Temperature
			note := ""
			if attempt > 0 {
				temp = t.Preset.RetryTemperature
				note = retryNote(in.Lines, pending, issues)
				st.RetriedLines += len(pending)
			}
			// The retry sends only the lines still pending: a batch split to fit the context
			// keeps the half that came back.
			outs, props, err := t.batch(ctx, &st, system, in.Lines, pending, in.Before, in.After, temp, note, attempt == 0)
			proposals = append(proposals, props...)
			if err != nil {
				for _, i := range pending {
					if issues[i] == nil {
						issues[i] = []string{translate.IssueMissing}
					}
				}
			}
			pending = t.accept(in.Lines, pending, outs, check, results, accepted, issues, attempt == 0)
			if err != nil && fatal(ctx, err) {
				return t.finish(in, results, accepted, masks), st, proposals, err
			}
		}
		// Rung 3: the failing lines in halves (the model sees fewer lines at a time).
		if len(pending) > 1 {
			half := (len(pending) + 1) / 2
			for _, part := range [][]int{pending[:half], pending[half:]} {
				outs, _, err := t.batch(ctx, &st, system, in.Lines, part, in.Before, in.After, t.Preset.RetryTemperature, "", false)
				t.accept(in.Lines, part, outs, check, results, accepted, issues, false)
				if err != nil && fatal(ctx, err) {
					return t.finish(in, results, accepted, masks), st, proposals, err
				}
			}
			pending = notAccepted(pending, accepted)
		}
	}
	// Rung 4: one line at a time.
	for _, i := range pending {
		out, err := t.line(ctx, &st, in.Lines[i].Masked.Text, t.Preset.Temperature)
		if err != nil {
			if fatal(ctx, err) {
				return results, st, proposals, err
			}
			continue
		}
		if t.Hint.LineMode && results[i].FirstIssues == nil {
			results[i].FirstIssues = check(in.Lines[i], out)
		}
		if is := check(in.Lines[i], out); len(is) == 0 {
			results[i].Text, accepted[i] = out, true
		} else {
			issues[i] = is
		}
	}
	pending = notAccepted(pending, accepted)
	// Rung 5: without the inner tags (tags were the problem): plain text, leading block kept.
	for _, i := range pending {
		if !in.Lines[i].Masked.HasTags() {
			continue
		}
		plain := in.Lines[i].Masked.WithoutTags()
		out, err := t.line(ctx, &st, plain.Text, t.Preset.RetryTemperature)
		if err != nil {
			if fatal(ctx, err) {
				return results, st, proposals, err
			}
			continue
		}
		if is := translate.CheckLine(det, plain, out, ctxLines, names); len(is) == 0 {
			masks[i] = plain
			results[i].Text, accepted[i], results[i].WithoutInnerTags = out, true, true
		}
	}
	// A model in a loop gives the same text for different lines.
	markRepeats(in.Lines, results, accepted)
	for i, l := range in.Lines {
		if !accepted[i] {
			results[i].Fallback = true
			results[i].Text = l.Masked.Text
			results[i].Final = l.Masked.Restore(l.Masked.Text)
			continue
		}
		results[i].Final = masks[i].Restore(results[i].Text)
	}
	if t.DebugText {
		for i, r := range results {
			t.Log.Debug().Int("id", r.ID).Str("src", in.Lines[i].Masked.Text).Str("out", r.Text).Strs("issues", r.FirstIssues).Bool("fallback", r.Fallback).Msg("subtranslate: line")
		}
	}
	return results, st, proposals, nil
}

func allIndexes(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

func notAccepted(idx []int, accepted []bool) []int {
	var out []int
	for _, i := range idx {
		if !accepted[i] {
			out = append(out, i)
		}
	}
	return out
}

// fatal: the chunk can't go on (cancelled, or the server is down): the caller keeps the lines
// already validated and tries later.
func fatal(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errors.Is(err, ErrLLMUnavailable) || errors.Is(err, ErrModelFailed)
}

// accept validates the answers of the pending lines and returns those still failing.
func (t *ChunkTranslator) accept(lines []ChunkLine, pending []int, outs map[int]string, check func(ChunkLine, string) []string,
	results []LineResult, accepted []bool, issues [][]string, first bool) []int {
	var still []int
	for _, i := range pending {
		out, ok := outs[lines[i].ID]
		var is []string
		if !ok {
			is = []string{translate.IssueMissing}
		} else {
			is = check(lines[i], out)
		}
		if first {
			results[i].FirstIssues = is
		}
		if len(is) == 0 {
			results[i].Text, accepted[i] = out, true
			continue
		}
		issues[i] = is
		still = append(still, i)
	}
	return still
}

// batch sends the lines idx of a chunk; the other lines of the chunk are not sent.
func (t *ChunkTranslator) batch(ctx context.Context, st *ChunkStats, system string, lines []ChunkLine, idx []int, before []ContextPair,
	after []string, temp float64, note string, proposals bool) (map[int]string, []domain.GlossaryProposal, error) {
	reqID := "b" + strconv.FormatInt(t.seq.Add(1), 10)
	req := BatchRequest{
		Model: t.Model, System: system, RequestID: reqID, Source: t.Pair.Source.Code, Target: t.Pair.Target.Code,
		ContextBefore: lastPairs(before, t.Preset.ContextBefore), ContextAfter: firstN(after, t.Preset.ContextAfter),
		RetryNote: note, Temperature: temp, TopP: t.Preset.TopP, Seed: t.Preset.Seed, NoThink: t.Hint.NoThink, Proposals: proposals,
	}
	chars := 0
	for _, i := range idx {
		l := lines[i]
		sec := (l.End - l.Start).Seconds()
		req.Lines = append(req.Lines, BatchLine{ID: l.ID, Who: l.Speaker, Sec: float64(int(sec*10)) / 10, Text: l.Masked.Text})
		chars += utf8.RuneCountInString(l.Masked.Text)
	}
	// Spanish is ~1.2× English; JSON adds a few tokens per line; proposals a little more.
	req.MaxTokens = 256 + chars + 12*len(idx)
	if proposals {
		req.MaxTokens += 160
	}
	// The prompt and the answer must fit in one context slot (a request that doesn't is cut off
	// by llama-server): a batch that wouldn't is sent in halves.
	if budget := ContextBudget(t.ContextTokens); len(idx) > 1 && EstimateTokens(req)+req.MaxTokens > budget {
		half := len(idx) / 2
		a, pa, err := t.batch(ctx, st, system, lines, idx[:half], before, after, temp, note, proposals)
		if err != nil {
			return a, pa, err
		}
		b, pb, err := t.batch(ctx, st, system, lines, idx[half:], before, after, temp, note, proposals)
		for k, v := range b {
			if a == nil {
				a = map[int]string{}
			}
			a[k] = v
		}
		return a, append(pa, pb...), err
	}
	reply, err := t.LLM.TranslateBatch(ctx, req)
	if err != nil {
		st.FailedRequests++
		t.logRequestError(err)
		return nil, nil, err
	}
	st.add(reply.Usage)
	if reply.RequestID != reqID {
		st.FailedRequests++
		return nil, nil, fmt.Errorf("reply id does not match the request")
	}
	return reply.Texts, reply.Proposals, nil
}

func (t *ChunkTranslator) line(ctx context.Context, st *ChunkStats, text string, temp float64) (string, error) {
	tmpl := t.Hint.LineTemplate
	prompt, err := translate.LinePrompt(tmpl, t.Pair, text)
	if err != nil {
		return "", err
	}
	req := LineRequest{Model: t.Model, Prompt: prompt, Temperature: temp, TopP: t.Preset.TopP, Seed: t.Preset.Seed,
		MaxTokens: 64 + 4*utf8.RuneCountInString(text), NoThink: t.Hint.NoThink}
	if t.Hint.RawTemplate != "" {
		req.RawPrompt = translate.WrapRawPrompt(t.Hint.RawTemplate, prompt)
	}
	reply, err := t.LLM.TranslateLine(ctx, req)
	if err != nil {
		st.FailedRequests++
		t.logRequestError(err)
		return "", err
	}
	st.add(reply.Usage)
	return cleanLineReply(reply.Text), nil
}

func lastPairs(p []ContextPair, n int) []ContextPair {
	if n <= 0 {
		return nil
	}
	if len(p) > n {
		return p[len(p)-n:]
	}
	return p
}

func firstN(s []string, n int) []string {
	if n <= 0 {
		return nil
	}
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (t *ChunkTranslator) logRequestError(err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	// Transport and JSON errors never contain subtitle text.
	t.Log.Warn().Str("model", t.Model).Str("pair", t.Pair.String()).Err(err).Msg("subtranslate: request failed")
}

// cleanLineReply trims what line-mode models add around a translation.
func cleanLineReply(s string) string {
	s = strings.TrimSpace(translate.StripThink(s))
	if i := strings.IndexByte(s, '\n'); i >= 0 && !strings.Contains(s[:i], markers.Break) {
		// Multi-line answers: a subtitle is one line; ⟦N⟧ carries breaks.
		if rest := strings.TrimSpace(s[i+1:]); rest != "" {
			s = s[:i] + markers.Break + strings.ReplaceAll(rest, "\n", " ")
		}
	}
	return strings.Trim(s, "\"“”")
}

// markRepeats rejects a text the model gave for three or more different source lines (a loop).
func markRepeats(lines []ChunkLine, results []LineResult, accepted []bool) {
	sources := map[string]map[string]bool{}
	for i, r := range results {
		if !accepted[i] {
			continue
		}
		k := translate.Normalize(markers.Plain(r.Text))
		if len(lang.Words(k)) < 3 {
			continue
		}
		if sources[k] == nil {
			sources[k] = map[string]bool{}
		}
		sources[k][translate.Normalize(markers.Plain(lines[i].Masked.Text))] = true
	}
	for i, r := range results {
		if accepted[i] && len(sources[translate.Normalize(markers.Plain(r.Text))]) >= 3 {
			accepted[i] = false
		}
	}
}

func issueHint(code string) string {
	switch code {
	case translate.IssueMissing:
		return "the line was missing from your answer"
	case translate.IssueEmpty:
		return "the translation was empty"
	case translate.IssueTags:
		return "keep every tag token exactly once, in the same order"
	case translate.IssueBreaks:
		return "use at most one ⟦N⟧"
	case translate.IssueLanguage:
		return "it was not translated into the target language"
	case translate.IssueUntranslated:
		return "it was copied without translating"
	case translate.IssueLength:
		return "keep about the same length as the source"
	case translate.IssueNumbers:
		return "keep the numbers of the source"
	case translate.IssueNote:
		return "no notes or explanations"
	case translate.IssueFormat:
		return "close each translation with its quote; never put the next item inside a translation"
	case translate.IssueContext:
		return "it repeated a context line instead of translating this one"
	case translate.IssueRepeat:
		return "several lines got the same text"
	case translate.IssueGlossary:
		return "use the glossary's names exactly"
	}
	return ""
}

// retryNote tells the model what was wrong with its previous answer (issue codes only).
func retryNote(lines []ChunkLine, pending []int, issues [][]string) string {
	var parts []string
	for _, i := range pending {
		var hints []string
		for _, is := range issues[i] {
			if h := issueHint(is); h != "" {
				hints = append(hints, h)
			}
			if is == translate.IssueTags && len(lines[i].Masked.Tags) > 0 {
				var toks []string
				for n := range lines[i].Masked.Tags {
					toks = append(toks, "⟦"+strconv.Itoa(n+1)+"⟧")
				}
				hints = append(hints, "required tags: "+strings.Join(toks, " "))
			}
		}
		parts = append(parts, fmt.Sprintf("id %d: %s", lines[i].ID, strings.Join(hints, "; ")))
	}
	if len(parts) == 0 {
		return ""
	}
	return "Your previous answer was rejected for these lines; translate all lines again and fix them: " + strings.Join(parts, ". ") + "."
}

// DefaultContextTokens is the context of one request on a 4 GB GPU (llama-server -c 8192 -np 1):
// "-c 16384 -np 2" doesn't fit there (the compute buffers run out of memory and it exits).
const DefaultContextTokens = 8192

// ContextBudget is what a request may use of the context: all of it but a margin for the chat
// template's own tokens and the estimate's error.
func ContextBudget(contextTokens int) int {
	if contextTokens <= 0 {
		contextTokens = DefaultContextTokens
	}
	return contextTokens - 512
}

// EstimateTokens is a conservative count of a batch request's prompt tokens: about three
// characters a token for Latin text (subtitle text, JSON punctuation and the placeholders
// tokenize short), but one token for each Chinese, Japanese or Korean character (they rarely
// share a token), plus the JSON of each line and context entry.
func EstimateTokens(req BatchRequest) int {
	latin, cjk := 80, 0
	add := func(s string, extra int) {
		latin += extra
		for _, r := range s {
			if isCJK(r) {
				cjk++
			} else {
				latin++
			}
		}
	}
	add(req.System, 0)
	add(req.RetryNote, 0)
	for _, l := range req.Lines {
		add(l.Text, 30)
		add(l.Who, 0)
	}
	for _, c := range req.ContextBefore {
		add(c.Src, 20)
		add(c.Tgt, 0)
	}
	for _, a := range req.ContextAfter {
		add(a, 4)
	}
	return latin/3 + cjk + 1
}

// isCJK reports whether a rune is a Chinese, Japanese or Korean character.
func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}

// finish fills Final for the lines accepted so far when a chunk stops early (the server went
// away): they are kept; the others are translated again later.
func (t *ChunkTranslator) finish(in ChunkInput, results []LineResult, accepted []bool, masks []markers.Masked) []LineResult {
	for i := range in.Lines {
		if accepted[i] {
			results[i].Final = masks[i].Restore(results[i].Text)
		}
	}
	return results
}
