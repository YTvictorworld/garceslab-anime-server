package domain

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"seanime/internal/modules/subtranslate/domain/translate"
)

// GlossaryKind is what a glossary entry is (A3.8).
type GlossaryKind string

// The glossary kinds.
const (
	GlossaryName   GlossaryKind = "name"   // a person, place, group or unique object: used exactly
	GlossaryTerm   GlossaryKind = "term"   // techniques, ranks, the series' jargon: fixed translation
	GlossaryPhrase GlossaryKind = "phrase" // catchphrases: always the same translation
	GlossaryIdiom  GlossaryKind = "idiom"  // expressions that are not translated literally
	GlossaryDoubt  GlossaryKind = "doubt"  // puns, invented words: waiting for a review
)

// GlossaryOrigin is where an entry came from.
type GlossaryOrigin string

// The glossary origins. A user entry is locked and always wins; an automatic one never
// overwrites it.
const (
	OriginSeed  GlossaryOrigin = "seed"  // the catalog's characters and titles
	OriginAuto  GlossaryOrigin = "auto"  // the memory of translated lines
	OriginModel GlossaryOrigin = "model" // proposed by the model ("g" in its answer)
	OriginUser  GlossaryOrigin = "user"  // written or corrected in the web
)

// GlossaryEntry is one fixed translation of a series (MediaID 0: the global glossary).
type GlossaryEntry struct {
	MediaID int
	Source  string
	Target  string
	Kind    GlossaryKind
	Origin  GlossaryOrigin
	Locked  bool
	// Review: shown under "To review" in the web (doubts and new automatic entries).
	Review bool
}

// MaxPromptGlossary is how many entries go into one prompt at most.
const MaxPromptGlossary = 30

// ForPrompt picks the entries whose source appears in the chunk's texts (lines and context),
// locked ones first, at most MaxPromptGlossary, so the prompt stays short.
func ForPrompt(entries []GlossaryEntry, texts []string) []translate.GlossaryEntry {
	joined := " " + translate.Normalize(strings.Join(texts, " ")) + " "
	var hits []GlossaryEntry
	for _, e := range entries {
		if e.Source == "" || e.Target == "" || e.Kind == GlossaryDoubt && !e.Locked {
			continue
		}
		n := translate.Normalize(e.Source)
		if n != "" && strings.Contains(joined, " "+n+" ") {
			hits = append(hits, e)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Locked != hits[j].Locked {
			return hits[i].Locked
		}
		return len(hits[i].Source) > len(hits[j].Source)
	})
	if len(hits) > MaxPromptGlossary {
		hits = hits[:MaxPromptGlossary]
	}
	out := make([]translate.GlossaryEntry, len(hits))
	for i, e := range hits {
		out[i] = translate.GlossaryEntry{Source: e.Source, Target: e.Target}
	}
	return out
}

// NamesForCheck are the entries the validator requires in a translation when their source is
// in the line: names and fixed terms.
func NamesForCheck(entries []GlossaryEntry) []translate.GlossaryEntry {
	var out []translate.GlossaryEntry
	for _, e := range entries {
		if e.Kind == GlossaryName || e.Kind == GlossaryTerm && e.Locked {
			out = append(out, translate.GlossaryEntry{Source: e.Source, Target: e.Target})
		}
	}
	return out
}

// Merge adds new entries to existing ones: a locked entry is never changed; a user entry
// replaces anything; an automatic entry only fills a missing source.
func Merge(existing []GlossaryEntry, add []GlossaryEntry) []GlossaryEntry {
	out := append([]GlossaryEntry(nil), existing...)
	idx := map[string]int{}
	for i, e := range out {
		idx[strings.ToLower(e.Source)] = i
	}
	for _, e := range add {
		k := strings.ToLower(e.Source)
		if k == "" {
			continue
		}
		i, ok := idx[k]
		switch {
		case !ok:
			idx[k] = len(out)
			out = append(out, e)
		case out[i].Locked && e.Origin != OriginUser:
		case e.Origin == OriginUser:
			out[i] = e
		}
	}
	return out
}

// TranslatedPair is a source line and its accepted translation, plain text.
type TranslatedPair struct {
	Source string
	Target string
}

// MemoryEntries finds names the model kept unchanged in several lines (A3.8, "memory"):
// capitalized words that don't start a sentence, appear in at least minCount translated
// lines and come out the same in the translation. They become automatic name entries
// waiting for a review.
func MemoryEntries(mediaID int, pairs []TranslatedPair, minCount int) []GlossaryEntry {
	if minCount < 1 {
		minCount = 3
	}
	count := map[string]int{}
	for _, p := range pairs {
		seen := map[string]bool{}
		for _, w := range properNouns(p.Source) {
			if seen[w] || !containsToken(p.Target, w) {
				continue
			}
			seen[w] = true
			count[w]++
		}
	}
	var out []GlossaryEntry
	for w, n := range count {
		if n >= minCount {
			out = append(out, GlossaryEntry{MediaID: mediaID, Source: w, Target: w, Kind: GlossaryName, Origin: OriginAuto, Review: true})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Source < out[j].Source })
	return out
}

func properNouns(s string) []string {
	var out []string
	sentenceStart := true
	for _, f := range strings.Fields(s) {
		w := strings.TrimFunc(f, func(r rune) bool { return !unicode.IsLetter(r) && r != '-' })
		if w != "" {
			r, _ := utf8.DecodeRuneInString(w)
			if !sentenceStart && unicode.IsUpper(r) && utf8.RuneCountInString(w) > 2 && strings.ToUpper(w) != w {
				out = append(out, w)
			}
			sentenceStart = false
		}
		if strings.ContainsAny(f[len(f)-1:], ".?!…") {
			sentenceStart = true
		}
	}
	return out
}

func containsToken(s, w string) bool {
	for _, f := range strings.Fields(s) {
		if strings.TrimFunc(f, func(r rune) bool { return !unicode.IsLetter(r) && r != '-' }) == w {
			return true
		}
	}
	return false
}

// GlossaryProposal is an entry the model proposed in its answer.
type GlossaryProposal struct {
	Source string
	Target string
	Kind   string
	Why    string
}

// MaxProposals is how many proposals of one answer are kept.
const MaxProposals = 3

// AcceptProposals keeps the valid proposals: at most MaxProposals, a known kind, a source that
// is in the chunk's source lines; they enter as model entries waiting for a review.
func AcceptProposals(mediaID int, props []GlossaryProposal, chunkSources []string) []GlossaryEntry {
	joined := " " + translate.Normalize(strings.Join(chunkSources, " ")) + " "
	var out []GlossaryEntry
	for _, p := range props {
		if len(out) == MaxProposals {
			break
		}
		kind := GlossaryKind(p.Kind)
		switch kind {
		case GlossaryTerm, GlossaryPhrase, GlossaryIdiom, GlossaryDoubt, GlossaryName:
		default:
			continue
		}
		n := translate.Normalize(p.Source)
		if n == "" || strings.TrimSpace(p.Target) == "" || !strings.Contains(joined, " "+n+" ") {
			continue
		}
		out = append(out, GlossaryEntry{MediaID: mediaID, Source: strings.TrimSpace(p.Source), Target: strings.TrimSpace(p.Target),
			Kind: kind, Origin: OriginModel, Review: true})
	}
	return out
}

// SeedEntries makes the first entries of a series from the catalog's character names (kept
// as written: personal names are never translated) and titles.
func SeedEntries(mediaID int, characterNames []string, titles []string) []GlossaryEntry {
	var out []GlossaryEntry
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if utf8.RuneCountInString(s) < 2 || seen[strings.ToLower(s)] {
			return
		}
		seen[strings.ToLower(s)] = true
		out = append(out, GlossaryEntry{MediaID: mediaID, Source: s, Target: s, Kind: GlossaryName, Origin: OriginSeed})
	}
	for _, n := range characterNames {
		add(n)
		// "Asta Staria" is also said "Asta".
		if parts := strings.Fields(n); len(parts) > 1 {
			add(parts[0])
		}
	}
	for _, t := range titles {
		add(t)
	}
	return out
}
