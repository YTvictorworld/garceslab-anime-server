package translate

import (
	"bytes"
	"strings"
	"text/template"

	"seanime/internal/modules/subtranslate/domain/lang"
)

// The system prompt is the same for every batch of a job (pair, preset, glossary), so
// llama-server can reuse its KV cache between requests. It is in English because
// small models follow rules better in English; the language-specific rules come from
// the registry (internal/subtranslate/lang/languages.json).
func systemTmpl() *template.Template {
	return template.Must(template.New("system").Parse(`You are a professional anime subtitle translator. Translate from {{.Source.Name}} into {{.Target.Name}}.
{{range .Target.TargetRules}}- {{.}}
{{end}}{{if .Source.SourceNotes}}
ABOUT THE SOURCE ({{.Source.Name}})
{{range .Source.SourceNotes}}- {{.}}
{{end}}{{end}}
OUTPUT
- Reply with ONLY this JSON: {"id":"<request id>","t":[[<id>,"<translation>"], ...]}
- Exactly as many pairs as input lines, the same ids as the input, in the same order. One input line = one output line. Never merge two lines, never split one, never skip one, never add one.
- Do not translate the "context_before" and "context_after" lines; they are only there so you understand the scene.

TAGS
- Tokens like ⟦1⟧, ⟦2⟧ are formatting tags (italics, colour). Copy each one exactly once, around the same words (an opening tag before the words it styles, its closing tag after them). Never invent new tags.
- Example: in "I ⟦1⟧really⟦2⟧ mean it!" the translation must put ⟦1⟧ before and ⟦2⟧ after the words that translate "really". A translation that drops a tag is rejected.
- ⟦N⟧ is a line break. Keep at most one; you may move it to a natural place.

STYLE
- Natural spoken {{.Target.Name}} as in a good fansub or a streaming subtitle: short, clear, idiomatic, not word for word. Keep each line about as long as the source (max ~{{.MaxChars}} characters per row).
- Keep the tone: casual stays casual, rude stays rude. Do not censor or soften insults and swearing, and do not add any that are not in the source.
- Honorifics: {{.HonorificsRule}}
- Never translate personal names; keep their order and romanization. Names of groups, places, techniques and titles: use the glossary; without a glossary entry keep them as in the source.
- English words the characters say inside Japanese speech ("Nice!", "OK", "Let's go!") are translated like the rest.
- Interjections and sounds (Huh?, Tch, Eh ?, Ah!): use the natural {{.Target.Name}} equivalent, or keep them if there is none.
- Puns and jokes that only work in the source language: translate the intent, with an equivalent joke if natural.
- No notes, no translator comments, no explanations, no romanization, no quotes around lines.
{{if .Glossary}}
GLOSSARY ({{.Source.Name}} → {{.Target.Name}})
{{range .Glossary}}- {{.Source}} → {{.Target}}
{{end}}{{end}}{{if .Series}}SERIES: {{.Series}}
{{end}}`))
}

// The line-mode prompts: one subtitle per request, plain text out. "translategemma"
// is the prompt TranslateGemma's chat template builds (names without the variant,
// codes with it), plus one sentence about the tags.
func lineTmpls() map[string]*template.Template {
	return map[string]*template.Template{
		"generic": template.Must(template.New("generic").Parse(`Translate this anime subtitle line from {{.Source.Name}} into {{.Target.Name}}. Keep tokens like ⟦1⟧ and ⟦N⟧ exactly as they are. Reply with the translation only.

{{.Text}}`)),
		"translategemma": template.Must(template.New("translategemma").Parse(`You are a professional {{.Source.ShortName}} ({{.Source.Code}}) to {{.Target.ShortName}} ({{.Target.Code}}) translator. Your goal is to accurately convey the meaning and nuances of the original {{.Source.ShortName}} text while adhering to {{.Target.ShortName}} grammar, vocabulary, and cultural sensitivities.
Produce only the {{.Target.ShortName}} translation, without any additional explanations or commentary. Keep tokens like ⟦1⟧ and ⟦N⟧ exactly as they are. Please translate the following {{.Source.ShortName}} text into {{.Target.ShortName}}:


{{.Text}}`)),
	}
}

// GlossaryEntry is a fixed translation of a name or term.
type GlossaryEntry struct {
	Source string
	Target string
}

// PromptInput is everything the system prompt depends on.
type PromptInput struct {
	Source, Target *lang.Language
	MaxChars       int
	HonorificsRule string
	Glossary       []GlossaryEntry
	Series         string
}

func HonorificsRule(mode string, target *lang.Language) string {
	if mode == "adapt" {
		eq := target.HonorificsAdapt
		if eq == "" {
			eq = "the usual equivalents"
		}
		return "Drop honorifics or adapt them naturally (" + eq + ") when they carry meaning."
	}
	return "Keep Japanese honorifics and kinship terms as written (-san, -kun, -chan, -sama, -senpai, -sensei, onii-chan, nee-san)."
}

// SystemPrompt renders the batch-mode system prompt.
func SystemPrompt(in PromptInput) (string, error) {
	var b bytes.Buffer
	if err := systemTmpl().Execute(&b, in); err != nil {
		return "", err
	}
	return strings.TrimSpace(b.String()), nil
}

// LinePrompt renders a line-mode prompt.
func LinePrompt(name string, pair lang.Pair, text string) (string, error) {
	tmpls := lineTmpls()
	t := tmpls[name]
	if t == nil {
		t = tmpls["generic"]
	}
	var b bytes.Buffer
	err := t.Execute(&b, struct {
		Source, Target *lang.Language
		Text           string
	}{pair.Source, pair.Target, text})
	return b.String(), err
}

// StripThink removes the <think>…</think> blocks of a hybrid model's answer.
func StripThink(s string) string {
	for {
		i := strings.Index(s, "<think>")
		if i < 0 {
			break
		}
		j := strings.Index(s[i:], "</think>")
		if j < 0 {
			s = s[:i]
			break
		}
		s = s[:i] + s[i+j+len("</think>"):]
	}
	return strings.TrimSpace(s)
}

// WrapRawPrompt wraps a line-mode prompt in a model's chat turn format for /completion
// ("" when the format is unknown).
func WrapRawPrompt(format, prompt string) string {
	if format == "gemma" {
		return "<start_of_turn>user\n" + prompt + "<end_of_turn>\n<start_of_turn>model\n"
	}
	return ""
}
