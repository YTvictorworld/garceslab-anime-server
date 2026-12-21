package translate

import (
	"fmt"
	"sort"
	"strings"
)

// PromptVersion identifies the prompt and output format. It is part of a translation's
// result key: bump it with every accepted prompt change, and new jobs get new results
// while the finished ones are kept.
const PromptVersion = 1

// Preset names. "equilibrado" is the default (a 4B model fully on the GPU, plan Adenda 3);
// "calidad" is optional and not installed by default; "rapido" is for tests and bulk work.
const (
	PresetFast     = "rapido"
	PresetBalanced = "equilibrado"
	PresetQuality  = "calidad"
)

// Honorifics modes: keep -san, -kun, senpai… as written (the owner's choice), or adapt them.
const (
	HonorificsKeep  = "keep"
	HonorificsAdapt = "adapt"
)

// Preset is a named set of batching and sampling options.
type Preset struct {
	Name             string
	BatchSize        int
	MaxBatchChars    int
	ContextBefore    int
	ContextAfter     int
	Temperature      float64
	RetryTemperature float64
	TopP             float64
	Seed             int
	MaxChars         int
	Honorifics       string
}

// Presets returns the built-in presets by name.
func Presets() map[string]Preset {
	base := Preset{
		MaxBatchChars: 6000, ContextBefore: 6, ContextAfter: 3,
		Temperature: 0.2, RetryTemperature: 0.4, TopP: 0.9, Seed: 42, MaxChars: 42, Honorifics: HonorificsKeep,
	}
	fast, balanced, quality := base, base, base
	fast.Name, fast.BatchSize, fast.ContextBefore, fast.ContextAfter = PresetFast, 40, 3, 0
	balanced.Name, balanced.BatchSize = PresetBalanced, 30
	quality.Name, quality.BatchSize, quality.MaxBatchChars, quality.ContextBefore = PresetQuality, 20, 4000, 8
	return map[string]Preset{PresetFast: fast, PresetBalanced: balanced, PresetQuality: quality}
}

// PresetByName returns a preset ("" = the default, equilibrado).
func PresetByName(name string) (Preset, error) {
	if name == "" {
		name = PresetBalanced
	}
	all := Presets()
	p, ok := all[name]
	if !ok {
		names := make([]string, 0, len(all))
		for n := range all {
			names = append(names, n)
		}
		sort.Strings(names)
		return Preset{}, fmt.Errorf("unknown preset %q (have %s)", name, strings.Join(names, ", "))
	}
	return p, nil
}

// ModelHint adapts the requests to a model family.
type ModelHint struct {
	// LineMode: one plain-text line per request (models that don't do JSON, like
	// TranslateGemma); otherwise batches with a JSON schema.
	LineMode bool
	// LineTemplate names the line-mode prompt ("generic" or "translategemma").
	LineTemplate string
	// NoThink turns the "thinking" mode of hybrid models off (Qwen3): wasted tokens and
	// broken JSON otherwise.
	NoThink bool
	// RawTemplate sends line-mode prompts to llama-server's /completion in this chat
	// format ("gemma").
	RawTemplate string
}

// HintFor returns the hint of a model name (lowercase substring, first match wins).
func HintFor(model string) ModelHint {
	m := strings.ToLower(model)
	switch {
	case strings.Contains(m, "translategemma"):
		return ModelHint{LineMode: true, LineTemplate: "translategemma", RawTemplate: "gemma"}
	case strings.Contains(m, "instruct-2507"):
		return ModelHint{} // Qwen3 Instruct-2507 has no thinking mode
	case strings.Contains(m, "qwen3"):
		return ModelHint{NoThink: true}
	}
	return ModelHint{}
}

// MaxCharsFor is the length hint of a line: max(preset, 1.15 × the source's characters).
func MaxCharsFor(p Preset, sourceChars int) int {
	n := int(float64(sourceChars)*1.15 + 0.5)
	if n < p.MaxChars {
		return p.MaxChars
	}
	return n
}
