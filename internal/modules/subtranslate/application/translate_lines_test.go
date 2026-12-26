package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/modules/subtranslate/domain/ass"
	"seanime/internal/modules/subtranslate/domain/lang"
	"seanime/internal/modules/subtranslate/domain/translate"
	"seanime/internal/modules/subtranslate/infrastructure/llm"
)

func newTranslator(t *testing.T, fake application.LLM) *application.ChunkTranslator {
	t.Helper()
	pair, err := lang.Default().NewPair("en", "es-419")
	if err != nil {
		t.Fatal(err)
	}
	preset, _ := translate.PresetByName("")
	return &application.ChunkTranslator{LLM: fake, Pair: pair, Preset: preset, Model: "equilibrado", Log: zerolog.Nop()}
}

func chunk(texts ...string) application.ChunkInput {
	var in application.ChunkInput
	for i, s := range texts {
		in.Lines = append(in.Lines, application.ChunkLine{ID: i, Start: time.Duration(i) * time.Second, End: time.Duration(i)*time.Second + 900*time.Millisecond, Masked: ass.Mask(s)})
	}
	return in
}

var sample = []string{
	`Where were you, Tomo? I waited for an hour!`,
	`I {\i1}swear{\i0} it wasn't\Nmy fault!`,
	`{\an8}We have to go back to the station now.`,
	`Riko, tell me what happened yesterday.`,
}

func TestTranslateChunkHappyPath(t *testing.T) {
	fake := &llm.Fake{}
	res, st, _, err := newTranslator(t, fake).TranslateChunk(context.Background(), chunk(sample...))
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != len(sample) || st.Requests != 1 {
		t.Fatalf("one batch, one result per line: %d results, %d requests", len(res), st.Requests)
	}
	for i, r := range res {
		if r.ID != i || r.Fallback || r.FirstIssues != nil {
			t.Fatalf("line %d: %+v", i, r)
		}
	}
	if !strings.HasPrefix(res[2].Final, `{\an8}`) || !strings.Contains(res[1].Final, `{\i1}`) || !strings.Contains(res[1].Final, `\N`) {
		t.Fatalf("tags restored: %q / %q", res[1].Final, res[2].Final)
	}
}

func TestRetryFixesBrokenTags(t *testing.T) {
	fake := &llm.Fake{}
	calls := 0
	fake.OnBatch = func(req application.BatchRequest, texts map[int]string) (map[int]string, error) {
		calls++
		if calls == 1 {
			texts[1] = strings.ReplaceAll(texts[1], "⟦2⟧", "")
		} else if req.Temperature != 0.4 || !strings.Contains(req.RetryNote, "required tags: ⟦1⟧ ⟦2⟧") {
			t.Errorf("the retry runs at 0.4 and says which tags: %v %q", req.Temperature, req.RetryNote)
		}
		return texts, nil
	}
	res, _, _, err := newTranslator(t, fake).TranslateChunk(context.Background(), chunk(sample...))
	if err != nil {
		t.Fatal(err)
	}
	if res[1].Fallback || len(res[1].FirstIssues) == 0 || res[1].FirstIssues[0] != translate.IssueTags {
		t.Fatalf("%+v", res[1])
	}
	if calls != 2 {
		t.Fatalf("calls %d", calls)
	}
}

func TestBrokenJSONGoesDownTheLadder(t *testing.T) {
	fake := &llm.Fake{}
	var sizes []int
	fake.OnBatch = func(req application.BatchRequest, texts map[int]string) (map[int]string, error) {
		sizes = append(sizes, len(req.Lines))
		return nil, errors.New("reply is not the expected JSON")
	}
	res, _, _, err := newTranslator(t, fake).TranslateChunk(context.Background(), chunk(sample...))
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{4, 4, 2, 2}; len(sizes) != len(want) || sizes[2] != 2 || sizes[3] != 2 {
		t.Fatalf("whole, whole again, then halves: %v", sizes)
	}
	_, lines := fake.Counts()
	if lines != 4 {
		t.Fatalf("then line by line: %d", lines)
	}
	for _, r := range res {
		if r.Fallback {
			t.Fatalf("line mode rescued every line: %+v", r)
		}
	}
}

func TestTagsKeepFailingDropsInnerTagsThenSource(t *testing.T) {
	fake := &llm.Fake{}
	fake.OnBatch = func(req application.BatchRequest, texts map[int]string) (map[int]string, error) {
		texts[1] = strings.ReplaceAll(texts[1], "⟦1⟧", "")
		return texts, nil
	}
	fake.OnLine = func(req application.LineRequest, text string) (string, error) {
		if strings.Contains(req.Prompt, "⟦1⟧") {
			return strings.ReplaceAll(text, "⟦1⟧", ""), nil
		}
		return text, nil
	}
	res, _, _, err := newTranslator(t, fake).TranslateChunk(context.Background(), chunk(sample...))
	if err != nil {
		t.Fatal(err)
	}
	if res[1].Fallback || !res[1].WithoutInnerTags || strings.Contains(res[1].Final, `{\i1}`) || !strings.Contains(res[1].Final, `\N`) {
		t.Fatalf("accepted without inner tags, the break kept: %+v", res[1])
	}
	// And when even that fails, the source line stays (times untouched).
	fake.OnLine = func(req application.LineRequest, text string) (string, error) { return "Where were you, Tomo?", nil }
	fake.OnBatch = func(req application.BatchRequest, texts map[int]string) (map[int]string, error) {
		texts[0] = "Where were you, Tomo? I waited for an hour!"
		return texts, nil
	}
	res, _, _, _ = newTranslator(t, fake).TranslateChunk(context.Background(), chunk(sample...))
	if !res[0].Fallback || res[0].Final != sample[0] {
		t.Fatalf("source kept on fallback: %+v", res[0])
	}
}

func TestLoopIsRejected(t *testing.T) {
	fake := &llm.Fake{}
	fake.OnBatch = func(req application.BatchRequest, texts map[int]string) (map[int]string, error) {
		for id := range texts {
			if id != 1 {
				texts[id] = "Vamos a la estación ahora mismo"
			}
		}
		return texts, nil
	}
	fake.OnLine = func(req application.LineRequest, text string) (string, error) {
		return "Vamos a la estación ahora mismo", nil
	}
	res, _, _, _ := newTranslator(t, fake).TranslateChunk(context.Background(), chunk(sample...))
	n := 0
	for _, r := range res {
		if r.Fallback {
			n++
		}
	}
	if n < 3 {
		t.Fatalf("the same text for three different lines is a loop: %d fallbacks", n)
	}
}

func TestUnavailableStopsTheChunk(t *testing.T) {
	fake := &llm.Fake{Down: true}
	_, _, _, err := newTranslator(t, fake).TranslateChunk(context.Background(), chunk(sample...))
	if !errors.Is(err, application.ErrLLMUnavailable) {
		t.Fatalf("a server that is down is an error, not a fallback: %v", err)
	}
}

func TestGlossaryNameMustSurvive(t *testing.T) {
	fake := &llm.Fake{}
	tr := newTranslator(t, fake)
	tr.Glossary = []domain.GlossaryEntry{{Source: "Riko", Target: "Riko", Kind: domain.GlossaryName}}
	fake.OnBatch = func(req application.BatchRequest, texts map[int]string) (map[int]string, error) {
		if !strings.Contains(req.System, "Riko → Riko") {
			t.Error("the glossary entry in the chunk goes into the prompt")
		}
		texts[3] = strings.Replace(texts[3], "Riko", "Rika", 1)
		return texts, nil
	}
	res, _, _, _ := tr.TranslateChunk(context.Background(), chunk(sample...))
	if len(res[3].FirstIssues) == 0 || res[3].FirstIssues[0] != translate.IssueGlossary {
		t.Fatalf("%+v", res[3])
	}
}

func TestContextIsSentButNotTranslated(t *testing.T) {
	fake := &llm.Fake{}
	in := chunk(sample[2:]...)
	in.Before = []application.ContextPair{{Src: "Hi.", Tgt: "Hola."}, {Src: "Bye."}}
	in.After = []string{"Wait!"}
	if _, _, _, err := newTranslator(t, fake).TranslateChunk(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	req := fake.Requests()[0]
	if len(req.ContextBefore) != 2 || req.ContextBefore[1].Tgt != "" || len(req.ContextAfter) != 1 || len(req.Lines) != 2 {
		t.Fatalf("%+v", req)
	}
}

// On a 4 GB GPU a request has 8192 tokens of context (-c 8192 -np 1): a batch whose prompt
// (system rules, glossary, context lines, the lines) and answer wouldn't fit is split in halves.
func TestBatchesFitInOneContextSlot(t *testing.T) {
	fake := &llm.Fake{}
	tr := newTranslator(t, fake)
	tr.ContextTokens = application.DefaultContextTokens
	tr.Preset.BatchSize, tr.Preset.MaxBatchChars = 40, 100000
	long := strings.Repeat("Where were you when the lights went out in the old station by the river? ", 3)
	var texts []string
	for i := 0; i < 40; i++ {
		texts = append(texts, long)
	}
	res, _, _, err := tr.TranslateChunk(context.Background(), chunk(texts...))
	require.NoError(t, err)
	require.Len(t, res, 40)
	reqs := fake.Requests()
	require.Greater(t, len(reqs), 1, "split")
	for _, r := range reqs {
		require.LessOrEqual(t, application.EstimateTokens(r)+r.MaxTokens, application.ContextBudget(application.DefaultContextTokens))
	}
	seen := map[int]bool{}
	for _, r := range reqs {
		for _, l := range r.Lines {
			require.False(t, seen[l.ID], "a line goes once")
			seen[l.ID] = true
		}
	}
	require.Len(t, seen, 40)
	for _, r := range res {
		require.False(t, r.Fallback)
	}
}

func TestDefaultsForA4GBGPU(t *testing.T) {
	st := application.DefaultSettings().Normalize()
	require.Equal(t, 1, st.Slots)
	require.Equal(t, 8192, st.ContextTokens)
}

// Review: when the second half of a split batch fails, the first half's translations are kept
// (not asked again), whether the failure is a bad answer or the model going away.
func TestSplitBatchKeepsTheHalfThatCameBack(t *testing.T) {
	long := strings.Repeat("Where were you when the lights went out in the old station by the river? ", 3)
	var texts []string
	for i := 0; i < 40; i++ {
		texts = append(texts, long)
	}
	for _, failure := range []error{errors.New("reply is not the expected JSON"), application.ErrModelFailed} {
		fake := &llm.Fake{}
		tr := newTranslator(t, fake)
		tr.ContextTokens = application.DefaultContextTokens
		tr.Preset.BatchSize, tr.Preset.MaxBatchChars = 40, 100000
		calls := 0
		fake.SetOnBatch(func(r application.BatchRequest, texts map[int]string) (map[int]string, error) {
			calls++
			if calls == 2 {
				return nil, failure
			}
			return texts, nil
		})
		res, _, _, err := tr.TranslateChunk(context.Background(), chunk(texts...))
		reqs := fake.Requests()
		first := map[int]bool{}
		for _, l := range reqs[0].Lines {
			first[l.ID] = true
		}
		for _, r := range res {
			if first[r.ID] {
				require.NotEmpty(t, r.Final, "%v: the first half is kept", failure)
				require.False(t, r.Fallback)
			}
		}
		if errors.Is(failure, application.ErrModelFailed) {
			require.ErrorIs(t, err, application.ErrModelFailed)
			continue
		}
		require.NoError(t, err)
		for _, r := range reqs[2:] {
			for _, l := range r.Lines {
				require.False(t, first[l.ID], "the first half isn't asked again")
			}
		}
	}
}

// Review: Chinese or Japanese text takes about a token a character, not one per three.
func TestTokenEstimateForCJK(t *testing.T) {
	zh := strings.Repeat("你昨天晚上去哪里了我一直在车站等你", 10) // 170 characters
	latin := strings.Repeat("abc", 57)            // 171 characters
	ez := application.EstimateTokens(application.BatchRequest{Lines: []application.BatchLine{{Text: zh}}})
	el := application.EstimateTokens(application.BatchRequest{Lines: []application.BatchLine{{Text: latin}}})
	require.GreaterOrEqual(t, ez, 170, "one token per CJK character at least")
	require.Less(t, el, 100, "Latin text stays about three characters a token")
}

// rawReplyLLM answers batches through the real reply parser: it writes the fake model's texts as
// the JSON the model sends, with raw pieces appended inside an item's string, and parses it back
// with llm.ParseBatchReply. Line requests go to the fake model.
type rawReplyLLM struct {
	*llm.Fake
	calls  int
	suffix func(call, id int) string
}

func (r *rawReplyLLM) TranslateBatch(ctx context.Context, req application.BatchRequest) (application.BatchReply, error) {
	reply, err := r.Fake.TranslateBatch(ctx, req)
	if err != nil {
		return reply, err
	}
	r.calls++
	var items []string
	for _, l := range req.Lines {
		q, _ := json.Marshal(reply.Texts[l.ID])
		items = append(items, fmt.Sprintf(`[%d,%s%s"]`, l.ID, q[:len(q)-1], r.suffix(r.calls, l.ID)))
	}
	id, texts, props, err := llm.ParseBatchReply(fmt.Sprintf(`{"id":%q,"t":[%s]}`, req.RequestID, strings.Join(items, ",")))
	return application.BatchReply{RequestID: id, Texts: texts, Proposals: props, Usage: reply.Usage}, err
}

// A batch answer whose text kept the next item's start is never accepted with it, through the real
// parser: a run-on tail naming the next id is cut (no retry for that line); a leftover in the
// middle of a text is rejected by the line checks and retried with a note saying why; a line that
// never comes back clean falls back to the source, never to the leftover.
func TestFormatLeftoversAreRetriedNeverKept(t *testing.T) {
	var notes []string
	fake := &llm.Fake{}
	fake.OnBatch = func(req application.BatchRequest, texts map[int]string) (map[int]string, error) {
		notes = append(notes, req.RetryNote)
		return texts, nil
	}
	r := &rawReplyLLM{Fake: fake, suffix: func(call, id int) string {
		switch {
		case call == 1 && id == 0:
			return `],[1,\"¿Lo hiciste solo?`
		case call == 1 && id == 1:
			return `],[2,`
		}
		return ""
	}}
	res, _, _, err := newTranslator(t, r).TranslateChunk(context.Background(), chunk(sample...))
	require.NoError(t, err)
	require.Equal(t, []string{translate.IssueFormat}, res[0].FirstIssues)
	require.Nil(t, res[1].FirstIssues, "the run-on tail naming the next id is cut: %+v", res[1])
	require.Len(t, notes, 2)
	require.Contains(t, notes[1], "close each translation with its quote")
	for _, r := range res {
		require.False(t, r.Fallback, "%+v", r)
		require.NotContains(t, r.Final, "],[")
	}

	always := &llm.Fake{}
	always.OnLine = func(req application.LineRequest, text string) (string, error) {
		return text + `],[91,`, nil
	}
	r = &rawReplyLLM{Fake: always, suffix: func(call, id int) string {
		if id == 2 {
			return `],[86,`
		}
		return ""
	}}
	res, _, _, err = newTranslator(t, r).TranslateChunk(context.Background(), chunk(sample...))
	require.NoError(t, err)
	require.True(t, res[2].Fallback, "%+v", res[2])
	require.Equal(t, sample[2], res[2].Final)
	for _, r := range res {
		require.NotContains(t, r.Final, "],[")
	}
}
