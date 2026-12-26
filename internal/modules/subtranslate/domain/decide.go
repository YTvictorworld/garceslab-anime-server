package domain

import (
	"sort"
	"strings"
)

// Track is a subtitle track of a file, as the release's track probe reads it from the
// Matroska header.
type Track struct {
	// Number is the Matroska track number (what the blocks carry).
	Number int
	// UID is the Matroska TrackUID (0 when unknown); part of the result key.
	UID uint64
	// Codec is the Matroska codec ID ("S_TEXT/ASS", "S_HDMV/PGS"…).
	Codec string
	// Languages are the canonical keys of the track's language tag, IETF tag and name.
	Languages []string
	Name      string
	Forced    bool
	Default   bool
}

// HasLanguage reports whether the track is in a language (canonical key, "es").
func (t Track) HasLanguage(key string) bool {
	for _, l := range t.Languages {
		if l == key {
			return true
		}
	}
	return false
}

// DecisionState is the answer to "translate this file?".
type DecisionState string

// The decision states.
const (
	// DecisionHasTarget: the file already has a complete track in the target language
	// (Spanish): nothing is translated, no job is created (the owner's rule).
	DecisionHasTarget DecisionState = "has-spanish"
	// DecisionNoSource: no text track to translate from (only PGS/VobSub, or nothing).
	DecisionNoSource DecisionState = "no-source"
	// DecisionTranslate: Source is the track to translate.
	DecisionTranslate DecisionState = "translate"
)

// DecideOptions are the settings the decision depends on.
type DecideOptions struct {
	// TargetBase is the target's canonical key ("es").
	TargetBase string
	// SourceOrder ranks the source languages (canonical keys, best first); others come
	// after them, Japanese last.
	SourceOrder []string
	// IgnoredLabels are the profile's ignored subtitle labels ("signs", "songs"): a track
	// whose name has one is not a complete track.
	IgnoredLabels []string
}

// DefaultSourceOrder is the plan's order of source languages after which any other comes.
func DefaultSourceOrder() []string { return []string{"en", "fr", "pt", "it", "de", "ru", "ar", "zh"} }

// DefaultIgnoredLabels are the profile defaults for "not a full subtitle track".
func DefaultIgnoredLabels() []string { return []string{"signs", "songs"} }

// Decision is the outcome of Decide.
type Decision struct {
	State DecisionState
	// Source is the chosen track (DecisionTranslate only).
	Source Track
	// Candidates are every translatable track, best first (Source is the first); the
	// check after extraction may fall back to the next one.
	Candidates []Track
}

// Decide applies the Spanish rule and picks the source track (plan §4.1):
//  1. a complete target-language track (not forced, no ignored label in its name) → nothing
//     to do;
//  2. otherwise the text tracks, best first: complete before forced or signs; by source
//     language order; "SDH/CC" slightly worse, "Full/Dialogue" better; ASS before SRT; the
//     default track; then file order.
func Decide(tracks []Track, opts DecideOptions) Decision {
	if opts.TargetBase == "" {
		opts.TargetBase = "es"
	}
	if opts.SourceOrder == nil {
		opts.SourceOrder = DefaultSourceOrder()
	}
	if opts.IgnoredLabels == nil {
		opts.IgnoredLabels = DefaultIgnoredLabels()
	}
	for _, t := range tracks {
		if t.HasLanguage(opts.TargetBase) && !t.Forced && !hasLabel(t.Name, opts.IgnoredLabels) {
			return Decision{State: DecisionHasTarget}
		}
	}
	var cands []Track
	for _, t := range tracks {
		if IsTextCodec(t.Codec) && !t.HasLanguage(opts.TargetBase) {
			cands = append(cands, t)
		}
	}
	if len(cands) == 0 {
		return Decision{State: DecisionNoSource}
	}
	pos := make(map[int]int, len(tracks))
	for i, t := range tracks {
		pos[t.Number] = i
	}
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if pa, pb := partial(a, opts.IgnoredLabels), partial(b, opts.IgnoredLabels); pa != pb {
			return !pa
		}
		if ra, rb := langRank(a, opts.SourceOrder), langRank(b, opts.SourceOrder); ra != rb {
			return ra < rb
		}
		if na, nb := nameScore(a.Name), nameScore(b.Name); na != nb {
			return na > nb
		}
		if aa, ab := IsASSCodec(a.Codec), IsASSCodec(b.Codec); aa != ab {
			return aa
		}
		if a.Default != b.Default {
			return a.Default
		}
		return pos[a.Number] < pos[b.Number]
	})
	return Decision{State: DecisionTranslate, Source: cands[0], Candidates: cands}
}

// partial: forced, or a signs/songs track by name.
func partial(t Track, ignored []string) bool {
	return t.Forced || hasLabel(t.Name, append([]string{"forced"}, ignored...))
}

func hasLabel(name string, labels []string) bool {
	n := strings.ToLower(name)
	for _, l := range labels {
		if l = strings.ToLower(strings.TrimSpace(l)); l != "" && strings.Contains(n, l) {
			return true
		}
	}
	return false
}

// langRank: the position in the source order; unknown or other languages after them;
// Japanese last (translating Japanese text works, but worse).
func langRank(t Track, order []string) int {
	best := len(order) + 1
	for _, l := range t.Languages {
		for i, o := range order {
			if l == o && i < best {
				best = i
			}
		}
		if l == "ja" && best == len(order)+1 {
			best = len(order) + 2
		}
	}
	return best
}

func nameScore(name string) int {
	n := strings.ToLower(name)
	s := 0
	if strings.Contains(n, "full") || strings.Contains(n, "dialog") {
		s++
	}
	if strings.Contains(n, "sdh") || strings.Contains(n, "[cc]") || strings.Contains(n, "(cc)") || n == "cc" {
		s--
	}
	return s
}

// SuspiciousSource reports whether an extracted source looks like a mislabelled signs track
// (plan §4.1, step 4): fewer than 30 % of the events of the next candidate, or fewer than 40
// dialogue lines in an episode longer than 15 minutes.
func SuspiciousSource(dialogueLines, nextCandidateLines int, episodeMinutes float64) bool {
	if nextCandidateLines > 0 && float64(dialogueLines) < 0.3*float64(nextCandidateLines) {
		return true
	}
	return episodeMinutes > 15 && dialogueLines < 40
}
