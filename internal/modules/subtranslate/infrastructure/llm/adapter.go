package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/modules/subtranslate/domain/translate"
)

// Service is the application's LLM port over an OpenAI-compatible server.
type Service struct {
	client *Client
}

var _ application.LLM = (*Service)(nil)

// NewService returns the port for a server at baseURL ("http://garceslab-llm:8080/v1"), with an
// optional API key (sent as a Bearer token, never logged).
func NewService(baseURL, apiKey string) *Service {
	c := NewClient(baseURL)
	c.APIKey = apiKey
	return &Service{client: c}
}

// batchInput is the user message of a batch (the wire format the prompt describes).
type batchInput struct {
	ID            string        `json:"id"`
	Source        string        `json:"source"`
	Target        string        `json:"target"`
	ContextBefore []contextPair `json:"context_before,omitempty"`
	Lines         []inputLine   `json:"lines"`
	ContextAfter  []string      `json:"context_after,omitempty"`
}

type contextPair struct {
	Src string `json:"src"`
	Tgt string `json:"tgt,omitempty"`
}

type inputLine struct {
	ID   int     `json:"id"`
	Who  string  `json:"who,omitempty"`
	Sec  float64 `json:"sec"`
	Text string  `json:"text"`
}

// UserMessage renders the user message of a batch.
func UserMessage(req application.BatchRequest) (string, error) {
	in := batchInput{ID: req.RequestID, Source: req.Source, Target: req.Target, ContextAfter: req.ContextAfter}
	for _, c := range req.ContextBefore {
		in.ContextBefore = append(in.ContextBefore, contextPair{Src: c.Src, Tgt: c.Tgt})
	}
	for _, l := range req.Lines {
		in.Lines = append(in.Lines, inputLine{ID: l.ID, Who: l.Who, Sec: l.Sec, Text: l.Text})
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(in); err != nil {
		return "", err
	}
	s := strings.TrimSpace(b.String())
	if req.Proposals {
		s += "\n\nOptionally add \"g\": up to 3 glossary proposals [{\"src\":…,\"es\":…,\"type\":\"term|phrase|idiom|doubt\",\"why\":…}] for recurring terms of these lines."
	}
	if req.RetryNote != "" {
		s += "\n\n" + req.RetryNote
	}
	return s, nil
}

// BatchSchema is the JSON schema of a batch answer: {"id": <request id>, "t": [[id, "text"],
// …]} with exactly the ids of the batch, in order, and optionally "g" (at most 3 glossary
// proposals). llama-server compiles it into a grammar, so the model cannot add, drop or reorder
// lines. ("items": false is not used: llama-server's converter rejects boolean schemas;
// maxItems already closes the arrays.)
func BatchSchema(requestID string, ids []int, proposals bool) json.RawMessage {
	items := make([]any, len(ids))
	for i, id := range ids {
		items[i] = map[string]any{
			"type":        "array",
			"prefixItems": []any{map[string]any{"const": id}, map[string]any{"type": "string"}},
			"minItems":    2,
			"maxItems":    2,
		}
	}
	props := map[string]any{
		"id": map[string]any{"const": requestID},
		"t": map[string]any{
			"type":        "array",
			"prefixItems": items,
			"minItems":    len(ids),
			"maxItems":    len(ids),
		},
	}
	if proposals {
		props["g"] = map[string]any{
			"type":     "array",
			"maxItems": domain.MaxProposals,
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"src":  map[string]any{"type": "string"},
					"es":   map[string]any{"type": "string"},
					"type": map[string]any{"enum": []string{"term", "phrase", "idiom", "doubt"}},
					"why":  map[string]any{"type": "string"},
				},
				"required":             []string{"src", "es", "type"},
				"additionalProperties": false,
			},
		}
	}
	schema := map[string]any{
		"type":                 "object",
		"properties":           props,
		"required":             []string{"id", "t"},
		"additionalProperties": false,
	}
	data, _ := json.Marshal(schema)
	return data
}

// runOnTailRe matches the start of the next item at the end of a text whose closing quote the
// model forgot: `"],[85,` (quote optional, with or without the next item's opening quote).
func runOnTailRe() *regexp.Regexp {
	return regexp.MustCompile(`\s*("?)\s*\]\s*,\s*\[\s*(\d+)\s*,\s*"?\s*$`)
}

// cutRunOnTail returns the text without a run-on tail naming next, and whether the text had a
// run-on tail at all. A quote just before the tail is kept when it closes a quote of the text
// (`Dijo "hola"],[2,` keeps `Dijo "hola"`).
func cutRunOnTail(text string, next int, hasNext bool) (string, bool, bool) {
	m := runOnTailRe().FindStringSubmatchIndex(text)
	if m == nil {
		return text, false, false
	}
	id, _ := strconv.Atoi(text[m[4]:m[5]])
	head := text[:m[0]]
	if m[3] > m[2] && strings.Count(head, `"`)%2 == 1 {
		head = text[:m[3]]
	}
	head = strings.TrimRightFunc(head, unicode.IsSpace)
	// Nothing but quotes and brackets before the tail (`]],[87,`): no translation at all.
	if !hasNext || id != next || strings.Trim(head, ` "[]`) == "" {
		return text, true, false
	}
	return head, true, true
}

// ParseBatchReply reads a batch answer, tolerating <think> blocks and code fences.
func ParseBatchReply(content string) (string, map[int]string, []domain.GlossaryProposal, error) {
	s := translate.StripThink(content)
	if i := strings.IndexByte(s, '{'); i >= 0 {
		s = s[i:]
	}
	if j := strings.LastIndexByte(s, '}'); j >= 0 {
		s = s[:j+1]
	}
	var reply struct {
		ID string            `json:"id"`
		T  []json.RawMessage `json:"t"`
		G  []struct {
			Src  string `json:"src"`
			Es   string `json:"es"`
			Type string `json:"type"`
			Why  string `json:"why"`
		} `json:"g"`
	}
	if err := json.Unmarshal([]byte(s), &reply); err != nil {
		return "", nil, nil, fmt.Errorf("reply is not the expected JSON: %w", err)
	}
	type item struct {
		id   int
		text string
	}
	var items []item
	for _, raw := range reply.T {
		var pair []any
		if err := json.Unmarshal(raw, &pair); err != nil || len(pair) != 2 {
			continue
		}
		id, ok1 := pair[0].(float64)
		text, ok2 := pair[1].(string)
		if ok1 && ok2 {
			items = append(items, item{int(id), text})
		}
	}
	out := make(map[int]string, len(items))
	for i, it := range items {
		text := it.text
		// A model that forgets an item's closing quote writes the next item's start inside the
		// text (`¿Qué?],[85,`) and its next quote closes the string; the next item still comes
		// with its own text. When the leftover names exactly the next item's id, the text before
		// it is the translation; otherwise which text is which line is not known, and the item is
		// left out (the line counts as missing and goes down the retry ladder). Other pieces of
		// the format are judged by the line checks, which see the source line.
		next, hasNext := 0, i+1 < len(items)
		if hasNext {
			next = items[i+1].id
		}
		cut, tail, ok := cutRunOnTail(text, next, hasNext)
		if tail && !ok {
			continue
		}
		text = cut
		if _, dup := out[it.id]; !dup {
			out[it.id] = text
		}
	}
	var props []domain.GlossaryProposal
	for _, g := range reply.G {
		props = append(props, domain.GlossaryProposal{Source: g.Src, Target: g.Es, Kind: g.Type, Why: g.Why})
	}
	return reply.ID, out, props, nil
}

// TranslateBatch implements application.LLM.
func (s *Service) TranslateBatch(ctx context.Context, req application.BatchRequest) (application.BatchReply, error) {
	user, err := UserMessage(req)
	if err != nil {
		return application.BatchReply{}, err
	}
	ids := make([]int, len(req.Lines))
	for i, l := range req.Lines {
		ids[i] = l.ID
	}
	resp, err := s.client.Complete(ctx, ChatRequest{
		Model:       req.Model,
		Messages:    []Message{{Role: "system", Content: req.System}, {Role: "user", Content: user}},
		Temperature: req.Temperature, TopP: req.TopP, Seed: req.Seed, MaxTokens: req.MaxTokens,
		Schema: BatchSchema(req.RequestID, ids, req.Proposals), NoThink: req.NoThink,
	})
	if err != nil {
		return application.BatchReply{}, classify(err)
	}
	usage := toUsage(resp)
	if strings.TrimSpace(translate.StripThink(resp.Content)) == "" && resp.CompletionTokens > 0 {
		return application.BatchReply{Usage: usage}, errors.New("empty answer after generating tokens: the model is probably thinking (start llama-server with --reasoning-budget 0)")
	}
	id, texts, props, err := ParseBatchReply(resp.Content)
	if err != nil {
		return application.BatchReply{Usage: usage}, err
	}
	return application.BatchReply{RequestID: id, Texts: texts, Proposals: props, Usage: usage}, nil
}

// TranslateLine implements application.LLM.
func (s *Service) TranslateLine(ctx context.Context, req application.LineRequest) (application.LineReply, error) {
	resp, err := s.client.Complete(ctx, ChatRequest{
		Model: req.Model, Messages: []Message{{Role: "user", Content: req.Prompt}},
		Temperature: req.Temperature, TopP: req.TopP, Seed: req.Seed, MaxTokens: req.MaxTokens,
		NoThink: req.NoThink, RawPrompt: req.RawPrompt,
	})
	if err != nil {
		return application.LineReply{}, classify(err)
	}
	return application.LineReply{Text: resp.Content, Usage: toUsage(resp)}, nil
}

// Models implements application.LLM.
func (s *Service) Models(ctx context.Context) ([]string, error) {
	m, err := s.client.Models(ctx)
	if err != nil {
		return nil, classify(err)
	}
	return m, nil
}

// Warm implements application.LLM: a one-token request loads the model (llama-swap starts it).
func (s *Service) Warm(ctx context.Context, model string) error {
	_, err := s.client.Complete(ctx, ChatRequest{Model: model, Messages: []Message{{Role: "user", Content: "hi"}}, MaxTokens: 1})
	if err != nil {
		return classify(err)
	}
	return nil
}

func toUsage(r ChatResponse) application.Usage {
	return application.Usage{PromptTokens: r.PromptTokens, CompletionTokens: r.CompletionTokens, PromptMS: r.PromptMS, PredictedMS: r.PredictedMS, Wall: r.Wall}
}

// classify marks a server that doesn't answer (connection refused, timeout, 502/503/504 from a
// proxy or a model still loading) as unavailable: the jobs wait instead of falling back.
func classify(err error) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	var he *HTTPError
	if errors.As(err, &he) {
		code := 0
		fmt.Sscanf(he.Status, "%d", &code)
		switch {
		case code == http.StatusBadGateway && modelStartFailed(he):
			// llama-swap answers 502 when llama-server couldn't start or failed its health check
			// (out of GPU memory, a wrong path or flag).
			return fmt.Errorf("%w: %s", application.ErrModelFailed, he.Status)
		case code == http.StatusBadGateway || code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout:
			return fmt.Errorf("%w: %s", application.ErrLLMUnavailable, he.Status)
		case code == http.StatusInternalServerError && modelStartFailed(he):
			return fmt.Errorf("%w: %s", application.ErrModelFailed, he.Status)
		}
		// Any other answer (a 500 about this request) is a failed request: the chunk's retry
		// ladder handles it.
		return err
	}
	var ne net.Error
	if errors.As(err, &ne) || strings.Contains(err.Error(), "connection refused") || strings.Contains(err.Error(), "no such host") {
		return fmt.Errorf("%w: %v", application.ErrLLMUnavailable, redact(err))
	}
	return err
}

// redact keeps only the error's kind: a URL with credentials must never reach the logs.
func redact(err error) string {
	var ue interface{ Unwrap() error }
	if errors.As(err, &ue) && ue.Unwrap() != nil {
		return ue.Unwrap().Error()
	}
	return "request failed"
}

// modelStartFailed recognises llama-swap's answer for a model that couldn't start: its error
// text names the process, its start or its health check.
func modelStartFailed(he *HTTPError) bool {
	t := strings.ToLower(he.Detail + " " + he.Body)
	for _, m := range []string{"unable to start", "failed to start", "start process", "upstream command exited", "process exited",
		"health check", "healthcheck", "exited prematurely", "cudamalloc", "out of memory"} {
		if strings.Contains(t, m) {
			return true
		}
	}
	return false
}
