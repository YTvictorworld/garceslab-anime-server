package autoselect

import (
	"regexp"

	"seanime/internal/modules/releases/application/trackprobe"
)

// NameRules are the word lists and regular expressions the auto-select reads release and file
// names with (language hints, the streaming source, the "same work?" check, the debrid file
// fallback) and the language table they use. Modules keep no package-level variables, and
// building them again on every call made ranking a search ten times slower, so they are built
// once (NewNameRules; releases.New does it for the whole module) and shared. They are read-only
// after NewNameRules, so safe for concurrent use. A nil *NameRules works too: it builds the
// rules for that call (tests, one-off callers).
type NameRules struct {
	langs *trackprobe.Languages

	// Language hints in release names (language_hints.go).
	hintTail         *regexp.Regexp
	hintSubWords     map[string]bool
	hintSubTokens    map[string]string
	hintSpanishTag   *regexp.Regexp
	hintShortSpanish map[string]bool
	hintMulti        *regexp.Regexp
	hintDubWords     map[string]bool

	// The subtitle languages of a streaming source (source_guess.go).
	sourceLanguages map[string]sourceLanguage
	webTokens       map[string]bool
	multiSub        *regexp.Regexp

	// The "same work?" check (identity.go).
	animeServices      map[string]bool
	animeServiceTags   map[string]string
	animeOnlyProviders map[string]bool
	animeOnlyIndexers  map[string]bool
	word               *regexp.Regexp
	nameMarker         *regexp.Regexp
	dramaBracket       *regexp.Regexp

	// The debrid file fallback (debrid_file_fallback.go).
	parenNumber  *regexp.Regexp
	multiEpisode *regexp.Regexp
	episodeWord  *regexp.Regexp
	dashNumber   *regexp.Regexp
}

// NewNameRules builds the rules on a language table (nil: a new one).
func NewNameRules(langs *trackprobe.Languages) *NameRules {
	if langs == nil {
		langs = trackprobe.NewLanguages()
	}
	return &NameRules{
		langs: langs,

		hintTail:         hintTailRe(),
		hintSubWords:     hintSubWords(),
		hintSubTokens:    hintSubTokens(),
		hintSpanishTag:   hintSpanishTagRe(),
		hintShortSpanish: hintShortSpanish(),
		hintMulti:        hintMultiRe(),
		hintDubWords:     hintDubWords(),

		sourceLanguages: sourceLanguages(),
		webTokens:       webTokens(),
		multiSub:        multiSubRe(),

		animeServices:      animeServices(),
		animeServiceTags:   animeServiceTags(),
		animeOnlyProviders: animeOnlyProviders(),
		animeOnlyIndexers:  animeOnlyIndexers(),
		word:               wordRe(),
		nameMarker:         nameMarkerRe(),
		dramaBracket:       dramaBracketRe(),

		parenNumber:  parenNumberRe(),
		multiEpisode: multiEpisodeRe(),
		episodeWord:  episodeWordRe(),
		dashNumber:   dashNumberRe(),
	}
}

// orNew is r, or new rules when r is nil.
func (r *NameRules) orNew() *NameRules {
	if r != nil {
		return r
	}
	return NewNameRules(nil)
}

// Languages is the language table the rules use.
func (r *NameRules) Languages() *trackprobe.Languages { return r.orNew().langs }
