package llm

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"seanime/internal/modules/subtranslate/application"
)

// FakeTranslate is the fake model's deterministic "translation": every placeholder, number and
// name (a capitalized word that doesn't start the line) is kept; every other word becomes a
// Spanish word of about the same length. The result passes the validator (Spanish function
// words, same tags, similar length), which is all tests and local development need.
func FakeTranslate(text string) string {
	re := regexp.MustCompile(`⟦(?:\d+|N)⟧`)
	var b strings.Builder
	last := 0
	first := true
	for _, loc := range re.FindAllStringIndex(text, -1) {
		b.WriteString(fakeWords(text[last:loc[0]], &first))
		b.WriteString(text[loc[0]:loc[1]])
		last = loc[1]
	}
	b.WriteString(fakeWords(text[last:], &first))
	return b.String()
}

func fakeWords(s string, first *bool) string {
	buckets := [][]string{
		{"yo", "de", "la", "el", "tu", "mi"},
		{"que", "muy", "los", "por", "las", "con"},
		{"pero", "todo", "algo", "bien", "aquí", "para"},
		{"vamos", "ahora", "nunca", "nada", "sabes"},
		{"porque", "también", "quiero", "tengo", "cuando"},
	}
	var b strings.Builder
	word := strings.Builder{}
	flush := func() {
		w := word.String()
		word.Reset()
		if w == "" {
			return
		}
		r, _ := utf8.DecodeRuneInString(w)
		isFirst := *first
		*first = false
		switch {
		case unicode.IsDigit(r):
			b.WriteString(w)
			return
		case unicode.IsUpper(r) && !isFirst:
			b.WriteString(w) // a name
			return
		}
		n := utf8.RuneCountInString(w)
		bi := n - 2
		if bi < 0 {
			bi = 0
		}
		if bi >= len(buckets) {
			bi = len(buckets) - 1
		}
		h := fnv.New32a()
		h.Write([]byte(strings.ToLower(w)))
		out := buckets[bi][int(h.Sum32())%len(buckets[bi])]
		if unicode.IsUpper(r) {
			out = strings.ToUpper(out[:1]) + out[1:]
		}
		b.WriteString(out)
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' {
			word.WriteRune(r)
			continue
		}
		flush()
		b.WriteRune(r)
	}
	flush()
	return b.String()
}

// Fake is an in-process application.LLM for tests: FakeTranslate for every line, with hooks
// to break answers, a gate to hold requests and counters.
type Fake struct {
	mu sync.Mutex
	// warms counts the Warm calls (Warms).
	warms int
	// OnBatch may change a batch's answer (or fail it); texts holds the default answer.
	OnBatch func(req application.BatchRequest, texts map[int]string) (map[int]string, error)
	// OnLine may change a line's answer (or fail it).
	OnLine func(req application.LineRequest, text string) (string, error)
	// Gate, when set, makes every request wait for a value (or ctx) before answering.
	Gate chan struct{}
	// ModelNames is what Models returns.
	ModelNames []string
	// Down makes every request fail as unavailable.
	Down bool

	batches, lines int
	requests       []application.BatchRequest
	arrived        []application.BatchRequest // every batch request, before the gate
}

// Arrived returns every batch request received so far, answered or still held by the gate, in
// arrival order.
func (f *Fake) Arrived() []application.BatchRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]application.BatchRequest(nil), f.arrived...)
}

var _ application.LLM = (*Fake)(nil)

func (f *Fake) wait(ctx context.Context) error {
	f.mu.Lock()
	gate, down := f.Gate, f.Down
	f.mu.Unlock()
	return waitOn(ctx, gate, down)
}

// waitOn holds a request at gate (nil: answer at once).
func waitOn(ctx context.Context, gate chan struct{}, down bool) error {
	if down {
		return application.ErrLLMUnavailable
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return ctx.Err()
}

// SetGate replaces the gate (nil: answer at once).
func (f *Fake) SetGate(g chan struct{}) {
	f.mu.Lock()
	f.Gate = g
	f.mu.Unlock()
}

// SetOnBatch replaces the batch hook.
func (f *Fake) SetOnBatch(h func(req application.BatchRequest, texts map[int]string) (map[int]string, error)) {
	f.mu.Lock()
	f.OnBatch = h
	f.mu.Unlock()
}

// SetOnLine replaces the line hook.
func (f *Fake) SetOnLine(h func(req application.LineRequest, text string) (string, error)) {
	f.mu.Lock()
	f.OnLine = h
	f.mu.Unlock()
}

// SetDown switches the fake server off or on.
func (f *Fake) SetDown(down bool) {
	f.mu.Lock()
	f.Down = down
	f.mu.Unlock()
}

// TranslateBatch implements application.LLM.
func (f *Fake) TranslateBatch(ctx context.Context, req application.BatchRequest) (application.BatchReply, error) {
	// The request is recorded and takes the gate in force at the same moment: a test that
	// waits for N arrivals knows they are all held at that gate (a request taking the gate
	// after the test swapped it hung the seek test on a slow CI run).
	f.mu.Lock()
	f.arrived = append(f.arrived, req)
	gate, down := f.Gate, f.Down
	f.mu.Unlock()
	if err := waitOn(ctx, gate, down); err != nil {
		return application.BatchReply{}, err
	}
	texts := make(map[int]string, len(req.Lines))
	for _, l := range req.Lines {
		texts[l.ID] = FakeTranslate(l.Text)
	}
	f.mu.Lock()
	f.batches++
	f.requests = append(f.requests, req)
	hook := f.OnBatch
	f.mu.Unlock()
	if hook != nil {
		var err error
		if texts, err = hook(req, texts); err != nil {
			return application.BatchReply{}, err
		}
	}
	return application.BatchReply{RequestID: req.RequestID, Texts: texts, Usage: application.Usage{CompletionTokens: 20 * len(req.Lines), Wall: time.Duration(len(req.Lines)) * 100 * time.Millisecond}}, nil
}

// TranslateLine implements application.LLM.
func (f *Fake) TranslateLine(ctx context.Context, req application.LineRequest) (application.LineReply, error) {
	if err := f.wait(ctx); err != nil {
		return application.LineReply{}, err
	}
	text := req.Prompt
	if i := strings.LastIndex(text, "\n\n"); i >= 0 {
		text = text[i+2:]
	}
	out := FakeTranslate(strings.TrimSpace(text))
	f.mu.Lock()
	f.lines++
	hook := f.OnLine
	f.mu.Unlock()
	if hook != nil {
		var err error
		if out, err = hook(req, out); err != nil {
			return application.LineReply{}, err
		}
	}
	return application.LineReply{Text: out, Usage: application.Usage{CompletionTokens: 20}}, nil
}

// Models implements application.LLM.
func (f *Fake) Models(ctx context.Context) ([]string, error) {
	if err := f.wait(ctx); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.ModelNames...), nil
}

// Warm implements application.LLM.
func (f *Fake) Warm(ctx context.Context, _ string) error {
	f.mu.Lock()
	down := f.Down
	f.warms++
	f.mu.Unlock()
	if down {
		return application.ErrLLMUnavailable
	}
	return nil
}

// Warms returns how many times the model was asked to load.
func (f *Fake) Warms() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.warms
}

// Counts returns how many batch and line requests were answered.
func (f *Fake) Counts() (batches, lines int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.batches, f.lines
}

// Requests returns the batch requests received.
func (f *Fake) Requests() []application.BatchRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]application.BatchRequest(nil), f.requests...)
}

// FakeServer is an OpenAI-compatible HTTP server answering with FakeTranslate: /health,
// /v1/models and /v1/chat/completions (JSON batches and plain lines). For local development
// (cmd/subtranslate-fakellm) and the client's tests. Never for production.
func FakeServer(models []string, delay time.Duration) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"status":"ok"}`)) })
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		data := make([]map[string]string, len(models))
		for i, m := range models {
			data[i] = map[string]string{"id": m}
		}
		json.NewEncoder(w).Encode(map[string]any{"data": data})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []Message `json:"messages"`
			Format   any       `json:"response_format"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) == 0 {
			http.Error(w, `{"error":{"message":"bad request"}}`, http.StatusBadRequest)
			return
		}
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		user := body.Messages[len(body.Messages)-1].Content
		content := ""
		if body.Format != nil {
			jsonPart := user
			if i := strings.Index(jsonPart, "\n\n"); i >= 0 {
				jsonPart = jsonPart[:i]
			}
			var in batchInput
			if err := json.Unmarshal([]byte(jsonPart), &in); err != nil {
				http.Error(w, `{"error":{"message":"bad user message"}}`, http.StatusBadRequest)
				return
			}
			pairs := make([][]any, len(in.Lines))
			for i, l := range in.Lines {
				pairs[i] = []any{l.ID, FakeTranslate(l.Text)}
			}
			data, _ := json.Marshal(map[string]any{"id": in.ID, "t": pairs})
			content = string(data)
		} else {
			text := user
			if i := strings.LastIndex(text, "\n\n"); i >= 0 {
				text = text[i+2:]
			}
			content = FakeTranslate(strings.TrimSpace(text))
		}
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": content}, "finish_reason": "stop"}},
			"usage":   map[string]int{"prompt_tokens": len(user) / 4, "completion_tokens": len(content) / 4},
		})
	})
	return mux
}
