// Package lang is the language registry of subtitle translation (Garceslab Anime).
//
// Every source and target language is an entry of builtinLanguages. An entry has a
// canonical tag (ISO 639-1, plus a region for variants such as "es-419"), the canonical
// key of BaseKey ("es", the same keys as the releases module's track probe), the
// rules that go into the prompt when it is the target, the notes that go into the
// prompt when it is the source, and a few function words used to tell whether a line
// is written in it.
package lang

import (
	"fmt"
	"sort"
	"strings"
)

// DefaultTarget is the target language when none is given: Latin American Spanish.
const DefaultTarget = "es-419"

// Language is one registry entry.
type Language struct {
	// Code is the canonical tag: ISO 639-1, with a region or script subtag for
	// variants ("es-419", "es-ES", "pt-BR").
	Code string
	// Base is the canonical key of BaseKey ("es" for every Spanish).
	Base string
	// Name is the English name used in prompts and reports.
	Name string
	// ShortName is the plain language name without the variant ("Spanish"), for
	// prompts that expect it (TranslateGemma's).
	ShortName  string
	NativeName string
	// DefaultForBase picks this entry when only the base language is known
	// ("spa", "Spanish" -> es-419).
	DefaultForBase bool
	// Aliases are other tags or names that mean exactly this variant (lowercase).
	Aliases []string
	// TargetRules go into the system prompt when this is the target language:
	// register, vocabulary, punctuation.
	TargetRules []string
	// SourceNotes go into the system prompt when this is the source language:
	// typography and register cues of subtitles written in it.
	SourceNotes []string
	// HonorificsAdapt lists the target-language equivalents used when
	// honorifics are adapted instead of kept.
	HonorificsAdapt string
	// Marks are characters typical of this language (¿¡ñ for Spanish).
	Marks string
	// FunctionWords are frequent short words of the language, lowercase.
	FunctionWords []string
}

// Registry holds the known languages.
type Registry struct {
	byCode map[string]*Language // lowercased code and aliases
	byBase map[string]*Language // default entry per base key
	list   []*Language
}

// Default returns the built-in registry. It panics only if builtinLanguages is invalid,
// which TestEmbeddedRegistry catches.
func Default() *Registry {
	r, err := New(builtinLanguages())
	if err != nil {
		panic(fmt.Sprintf("subtranslate/lang: built-in languages: %v", err))
	}
	return r
}

// New builds a registry from entries (later entries replace earlier ones with the same code).
func New(languages []Language) (*Registry, error) {
	r := &Registry{byCode: map[string]*Language{}, byBase: map[string]*Language{}}
	for i := range languages {
		l := languages[i]
		if err := l.validate(); err != nil {
			return nil, err
		}
		if l.ShortName == "" {
			l.ShortName = l.Name
		}
		words := make([]string, len(l.FunctionWords))
		for j, w := range l.FunctionWords {
			words[j] = strings.ToLower(w)
		}
		l.FunctionWords = words
		r.add(&l)
	}
	for _, l := range r.list {
		if r.byBase[l.Base] == nil {
			// A base with a single variant and no explicit default.
			r.byBase[l.Base] = l
		}
	}
	return r, nil
}

func (l *Language) validate() error {
	if l.Code == "" || l.Base == "" || l.Name == "" {
		return fmt.Errorf("language entry %q: code, base and name are required", l.Code)
	}
	if got := BaseKey(l.Code); got != l.Base {
		return fmt.Errorf("language %q: base %q does not match the canonical key %q (BaseKey)", l.Code, l.Base, got)
	}
	if len(l.FunctionWords) < 10 {
		return fmt.Errorf("language %q: needs at least 10 function words to detect untranslated lines", l.Code)
	}
	return nil
}

func (r *Registry) add(l *Language) {
	key := strings.ToLower(l.Code)
	if old := r.byCode[key]; old != nil {
		for i, x := range r.list {
			if x == old {
				r.list = append(r.list[:i], r.list[i+1:]...)
				break
			}
		}
		if r.byBase[old.Base] == old {
			delete(r.byBase, old.Base)
		}
		for k, v := range r.byCode {
			if v == old {
				delete(r.byCode, k)
			}
		}
	}
	r.list = append(r.list, l)
	r.byCode[key] = l
	for _, a := range l.Aliases {
		a = strings.ToLower(strings.TrimSpace(a))
		if _, taken := r.byCode[a]; !taken || a == key {
			r.byCode[a] = l
		}
	}
	if l.DefaultForBase {
		r.byBase[l.Base] = l
	}
}

// Resolve turns any code, IETF tag or name the server understands ("es-419",
// "spa", "Español", "fr-FR", "French") into a registry entry. An exact code or
// alias wins; otherwise the base language's default variant is used.
func (r *Registry) Resolve(value string) (*Language, error) {
	v := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(value, "_", "-")))
	if v == "" {
		return nil, fmt.Errorf("empty language")
	}
	if l := r.byCode[v]; l != nil {
		return l, nil
	}
	base := BaseKey(v)
	if l := r.byBase[base]; l != nil {
		return l, nil
	}
	return nil, fmt.Errorf("language %q is not in the registry (known: %s); add an entry to builtinLanguages", value, strings.Join(r.Codes(), ", "))
}

// Codes lists the registered codes, sorted.
func (r *Registry) Codes() []string {
	out := make([]string, 0, len(r.list))
	for _, l := range r.list {
		out = append(out, l.Code)
	}
	sort.Strings(out)
	return out
}

// Pair is a source -> target translation direction.
type Pair struct {
	Source *Language
	Target *Language
}

// String is the pair as used in reports ("en→es-419").
func (p Pair) String() string { return p.Source.Code + "→" + p.Target.Code }

// NewPair resolves both languages of a pair.
func (r *Registry) NewPair(source, target string) (Pair, error) {
	s, err := r.Resolve(source)
	if err != nil {
		return Pair{}, fmt.Errorf("source: %w", err)
	}
	t, err := r.Resolve(target)
	if err != nil {
		return Pair{}, fmt.Errorf("target: %w", err)
	}
	if s.Base == t.Base {
		return Pair{}, fmt.Errorf("source %s and target %s are the same language", s.Code, t.Code)
	}
	return Pair{Source: s, Target: t}, nil
}
