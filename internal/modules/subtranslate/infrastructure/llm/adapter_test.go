package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/domain/lang"
	"seanime/internal/modules/subtranslate/domain/markers"
	"seanime/internal/modules/subtranslate/domain/translate"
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

// A real episode (Qwen3-4B through llama-server) ended 16 of 351 lines with `],[N,`: the model
// forgot an item's closing quote, so the next item's start landed inside the text and its next
// quote closed the string. The leftover must never reach the subtitle.
func TestParseBatchReplyRunTogetherItems(t *testing.T) {
	reply := `{"id":"b9","t":[` +
		`[82,"¿Qué haces aquí⟦N⟧tan temprano en la mañana?],[83,"],[83,"Vine a verte."],` +
		`[84,"¿Qué?],[85,"],[85,"¿Lo hiciste solo?],[86,"],[86,"Sí."],` +
		`[90,"¡Buenos días!],[91,"],[91,"Hola."],` +
		`[149,"¡Uf, uff, uff, uff, uff!],[150,"],[150,"Ya llegamos."]]}`
	id, texts, _, err := ParseBatchReply(reply)
	if err != nil || id != "b9" {
		t.Fatalf("%s %v", id, err)
	}
	want := map[int]string{
		82: "¿Qué haces aquí⟦N⟧tan temprano en la mañana?", 83: "Vine a verte.",
		84: "¿Qué?", 85: "¿Lo hiciste solo?", 86: "Sí.",
		90: "¡Buenos días!", 91: "Hola.",
		149: "¡Uf, uff, uff, uff, uff!", 150: "Ya llegamos.",
	}
	for k, v := range want {
		if texts[k] != v {
			t.Errorf("id %d: %q, want %q", k, texts[k], v)
		}
	}
	if len(texts) != len(want) {
		t.Errorf("%d texts, want %d: %v", len(texts), len(want), texts)
	}
}

// When the leftover doesn't name the next item (or there is none, or nothing is before it), which
// text belongs to which line is not known: the item is left out (missing → the retry ladder),
// never accepted with the leftover.
func TestParseBatchReplyAmbiguousRunOnIsDropped(t *testing.T) {
	cases := map[string]string{
		"wrong next id": `{"id":"b1","t":[[84,"¿Qué?],[85,"],[86,"Sí."]]}`,
		"last item":     `{"id":"b1","t":[[86,"Sí."],[84,"¡Buenos días!],[91,"]]}`,
		"empty head":    `{"id":"b1","t":[[84,"],[85,"],[85,"Sí."]]}`,
		"only a quote":  `{"id":"b1","t":[[84,"\"],[85,"],[85,"Sí."]]}`,
		"only brackets": `{"id":"b1","t":[[84,"]],[85,"],[85,"Sí."]]}`,
	}
	for name, reply := range cases {
		_, texts, _, err := ParseBatchReply(reply)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got, ok := texts[84]; ok {
			t.Errorf("%s: id 84 accepted as %q", name, got)
		}
	}
}

// A quote before the run-on tail is kept when it closes a quote of the line, and dropped when it
// is the item's own closing quote.
func TestParseBatchReplyRunOnKeepsBalancedQuotes(t *testing.T) {
	_, texts, _, err := ParseBatchReply(`{"id":"b1","t":[[1,"Dijo \"hola\"],[2,"],[2,"¿Qué?\"],[3,"],[3,"Sí."]]}`)
	if err != nil {
		t.Fatal(err)
	}
	if texts[1] != `Dijo "hola"` || texts[2] != "¿Qué?" || texts[3] != "Sí." {
		t.Fatalf("%v", texts)
	}
}

// Other pieces of the format are left to the line checks, which see the source: the parser keeps
// them, CheckLine rejects them unless the source has them too; bracket styles of real subtitles
// pass both.
func TestFormatLeftoversThroughParserAndCheckLine(t *testing.T) {
	pair, err := lang.Default().NewPair("en", "es-419")
	if err != nil {
		t.Fatal(err)
	}
	det := lang.NewDetector(pair)
	cases := []struct {
		src, out string
		debris   bool
	}{
		{"What? Did you do it alone?", `¿Qué?],[85,\"¿Lo hiciste solo?`, true},
		{"What are you doing?", `¿Qué haces? [85,`, true},
		{"What are you doing?", `{\"id\":\"b1\",\"t\":[`, true},
		{"[Laughter], [Applause]", "[Risas], [Aplausos]", false},
		{"[Music], [Screaming]", "[Música], [Gritos]", false},
		{`[Sign: "Closed"]`, `[Cartel: \"Cerrado\"]`, false},
		{`[Singing "Happy Birthday"]`, `[Cantando \"Feliz cumpleaños\"]`, false},
		{`He said "yeah"], and left`, `Dijo \"ya\"], y se fue`, false},
		{"Type ],[2, to go on to the next page", "Escribe ],[2, para pasar a la página siguiente", false},
	}
	for i, c := range cases {
		reply := fmt.Sprintf(`{"id":"b1","t":[[%d,"%s"],[%d,"Sí."]]}`, i, c.out, i+100)
		_, texts, _, err := ParseBatchReply(reply)
		if err != nil {
			t.Fatalf("%q: %v", c.out, err)
		}
		out, ok := texts[i]
		if !ok {
			t.Errorf("%q: the parser dropped it; the line checks judge it", c.out)
			continue
		}
		issues := translate.CheckLine(det, markers.Masked{Text: c.src}, out, nil, nil)
		if got := slices.Contains(issues, translate.IssueFormat); got != c.debris {
			t.Errorf("%q (source %q): format issue %v, want %v (%v)", out, c.src, got, c.debris, issues)
		}
	}
}

// rawEpisodeReply is a real reply of Qwen3-4B (IQ4_XS, llama-server with the batch schema) to the
// chunk of lines 80-95 of a real episode, captured with the production prompt: after a forgotten
// closing quote the next item's start lands in the text and the grammar repeats the item, and some
// items hold nothing but leftovers (`]],[87,`).
const rawEpisodeReply = `{"id":"b1","t":[[80,"Sí."],[81,"Eres exactamente el niño que buscamos."],[82,"¿Qué haces aquí⟦N⟧tan temprano en la mañana?],[83,"],[83,"Limpie el salón de práctica."],[84,"¿Qué?],[85,"],[85,"¿Lo hiciste solo?],[86,"],[86,"Claro. Es el trabajo de un principiante."],[87,"]],[87,"],[88,"]],[88,"],[89,"]],[89,"],[90,"¡Buenos días!],[91,"],[91,"¡Buenos días!],[92,"],[92,"¡Buenos días!],[93,"],[93,"Listo cuando quieras."],[94,"]],[94,"],[95,"]],[95,"]],"g":[ {"es":"trabajo de un principiante","src":"It's a newbie's job.","type":"phrase","why":"Explica la responsabilidad esperada de un novato en el entorno."},{"es":"difusión de magivision","src":"the proliferation of magivision","type":"phrase","why":"Término clave que se repite en el contexto de expansión tecnológica."},{"es":"Señorita Sharro","src":"Miss Sharro","type":"term","why":"Nombre formal usado en el contexto profesional."} ]}`

func TestParseBatchReplyRealEpisodeReply(t *testing.T) {
	id, texts, props, err := ParseBatchReply(rawEpisodeReply)
	if err != nil || id != "b1" || len(props) != 3 {
		t.Fatalf("%s %v %v", id, props, err)
	}
	want := map[int]string{
		80: "Sí.", 81: "Eres exactamente el niño que buscamos.", 82: "¿Qué haces aquí⟦N⟧tan temprano en la mañana?",
		83: "Limpie el salón de práctica.", 84: "¿Qué?", 85: "¿Lo hiciste solo?", 86: "Claro. Es el trabajo de un principiante.",
		90: "¡Buenos días!", 91: "¡Buenos días!", 92: "¡Buenos días!", 93: "Listo cuando quieras.",
	}
	for k, v := range want {
		if texts[k] != v {
			t.Errorf("id %d: %q, want %q", k, texts[k], v)
		}
	}
	// 87, 88, 89, 94 and 95 hold only leftovers: missing, so the retry translates them.
	for _, k := range []int{87, 88, 89, 94, 95} {
		if got, ok := texts[k]; ok {
			t.Errorf("id %d accepted as %q", k, got)
		}
	}
	if len(texts) != len(want) {
		t.Errorf("%d texts, want %d: %v", len(texts), len(want), texts)
	}
}
