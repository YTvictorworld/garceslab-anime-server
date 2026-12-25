package llm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"seanime/internal/modules/subtranslate/application"
)

func TestServiceAgainstTheFakeServer(t *testing.T) {
	srv := httptest.NewServer(FakeServer([]string{"equilibrado"}, 0))
	defer srv.Close()
	s := NewService(srv.URL+"/v1", "")
	ctx := context.Background()
	models, err := s.Models(ctx)
	if err != nil || len(models) != 1 || models[0] != "equilibrado" {
		t.Fatalf("models %v %v", models, err)
	}
	reply, err := s.TranslateBatch(ctx, application.BatchRequest{RequestID: "b7", Source: "en", Target: "es-419", System: "sys",
		Lines: []application.BatchLine{{ID: 3, Text: "I ⟦1⟧swear⟦2⟧ it wasn't⟦N⟧my fault, Tomo!"}, {ID: 4, Text: "Where were you?"}}})
	if err != nil {
		t.Fatal(err)
	}
	if reply.RequestID != "b7" || len(reply.Texts) != 2 {
		t.Fatalf("%+v", reply)
	}
	if got := reply.Texts[3]; !strings.Contains(got, "⟦1⟧") || !strings.Contains(got, "⟦2⟧") || !strings.Contains(got, "⟦N⟧") || !strings.Contains(got, "Tomo") {
		t.Fatalf("placeholders and names kept: %q", got)
	}
	line, err := s.TranslateLine(ctx, application.LineRequest{Prompt: "Translate this.\n\nGood morning"})
	if err != nil || line.Text == "" || strings.Contains(line.Text, "morning") {
		t.Fatalf("%+v %v", line, err)
	}
	if err := s.Warm(ctx, "equilibrado"); err != nil {
		t.Fatal(err)
	}
}

func TestServiceDownIsUnavailable(t *testing.T) {
	srv := httptest.NewServer(FakeServer(nil, 0))
	url := srv.URL
	srv.Close()
	s := NewService(url+"/v1", "secret-key")
	_, err := s.TranslateBatch(context.Background(), application.BatchRequest{RequestID: "b1", Lines: []application.BatchLine{{ID: 0, Text: "x"}}})
	if !errors.Is(err, application.ErrLLMUnavailable) {
		t.Fatalf("a closed server is unavailable: %v", err)
	}
	if strings.Contains(err.Error(), "secret-key") {
		t.Fatal("the key never appears in errors")
	}
}

func TestParseBatchReplyWithProposals(t *testing.T) {
	id, texts, props, err := ParseBatchReply("<think>x</think>```json\n{\"id\":\"b2\",\"t\":[[0,\"Hola\"],[0,\"dup\"],[1,\"Adiós\"]],\"g\":[{\"src\":\"Bankai\",\"es\":\"Bankai\",\"type\":\"term\"}]}\n```")
	if err != nil || id != "b2" || texts[0] != "Hola" || texts[1] != "Adiós" || len(props) != 1 || props[0].Kind != "term" {
		t.Fatalf("%s %v %v %v", id, texts, props, err)
	}
	if _, _, _, err := ParseBatchReply("not json"); err == nil {
		t.Fatal("broken JSON is an error")
	}
	schema := string(BatchSchema("b1", []int{4, 5}, true))
	for _, want := range []string{`"const":"b1"`, `"const":4`, `"minItems":2`, `"g"`, `"maxItems":3`} {
		if !strings.Contains(schema, want) {
			t.Fatalf("schema lacks %s: %s", want, schema)
		}
	}
	msg, _ := UserMessage(application.BatchRequest{RequestID: "b1", Source: "en", Target: "es-419", Lines: []application.BatchLine{{ID: 1, Text: "<i>hi</i>"}}, RetryNote: "fix id 1"})
	if !strings.Contains(msg, "<i>hi</i>") || !strings.HasSuffix(msg, "fix id 1") {
		t.Fatalf("no HTML escaping, note at the end: %q", msg)
	}
}

func TestFakeTranslateKeepsWhatMatters(t *testing.T) {
	got := FakeTranslate("Riko, it's 3 o'clock⟦N⟧and Tomo ⟦1⟧left⟦2⟧.")
	for _, want := range []string{"⟦N⟧", "⟦1⟧", "⟦2⟧", "3", "Tomo"} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q lacks %q", got, want)
		}
	}
	if FakeTranslate("Where were you?") != FakeTranslate("Where were you?") {
		t.Fatal("deterministic")
	}
}

// llama-swap answers 502 when llama-server couldn't start or failed its health check: that is
// "the model couldn't start". A 500 about one request is a failed request (the retry ladder),
// and a 502 without llama-swap's start error is an unavailable server.
func TestModelThatCouldNotStart(t *testing.T) {
	cases := []struct {
		code int
		body string
		want error
	}{
		{502, "unable to start process: upstream command exited prematurely", application.ErrModelFailed},
		{502, `{"error":{"message":"health check timed out"}}`, application.ErrModelFailed},
		{500, `{"error":{"message":"upstream command exited prematurely: cudaMalloc failed: out of memory"}}`, application.ErrModelFailed},
		{502, "bad gateway", application.ErrLLMUnavailable},
		{500, `{"error":{"message":"the request exceeds the available context size"}}`, nil},
	}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(c.code)
			_, _ = w.Write([]byte(c.body))
		}))
		_, err := NewService(srv.URL+"/v1", "").TranslateBatch(context.Background(), application.BatchRequest{RequestID: "b1", Lines: []application.BatchLine{{ID: 0, Text: "x"}}})
		srv.Close()
		if err == nil {
			t.Fatalf("%d %s: no error", c.code, c.body)
		}
		if c.want == nil {
			if errors.Is(err, application.ErrModelFailed) || errors.Is(err, application.ErrLLMUnavailable) {
				t.Errorf("%d %s: a request-specific error must not stop the chunk for good: %v", c.code, c.body, err)
			}
			continue
		}
		if !errors.Is(err, c.want) {
			t.Errorf("%d %s: %v, want %v", c.code, c.body, err, c.want)
		}
	}
}
