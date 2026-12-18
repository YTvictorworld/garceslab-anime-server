package autoselect

// Garceslab Anime: the subtitle languages a release probably has, from its
// streaming source, for a cached candidate whose tracks couldn't be read in
// time (#70). It's the weakest signal: the tracks, then a language in the
// name (language_hints.go), then this. It never applies to uncached releases
// nor to candidates that weren't checked.
//
// Only sources whose WEB releases had Spanish in every probed file are listed
// (the production probe cache, December 2026: 16 of 16 CR files and 4 of 4
// DSNP files had Spanish and English text tracks). Sources that vary per show
// or lacked Spanish there aren't: AMZN (Nia Liston: no Spanish), BILI / Bilibili
// (English, Indonesian, Thai, Chinese), ADN, HIDIVE (English only).

import (
	"regexp"
)

// sourceLanguage is what a source's WEB releases carry: the label for logs and the languages.
type sourceLanguage struct {
	label string
	langs []string
}

// sourceLanguages are the subtitle languages the WEB releases of a source
// carry. Keys are name tokens (lowercase).
func sourceLanguages() map[string]sourceLanguage {
	return map[string]sourceLanguage{
		"cr":          {"CR release", []string{"en", "es", "pt", "fr", "de"}},
		"crunchyroll": {"CR release", []string{"en", "es", "pt", "fr", "de"}},
		"dsnp":        {"DSNP release", []string{"en", "es", "pt", "fr", "de"}},
		"nf":          {"NF release", []string{"en", "es", "pt", "fr", "de"}},
		"netflix":     {"NF release", []string{"en", "es", "pt", "fr", "de"}},
	}
}

// webTokens mark a streaming (WEB) release, which keeps the source's tracks.
func webTokens() map[string]bool {
	return map[string]bool{"web": true, "webdl": true, "webrip": true}
}

// multiSubRe matches names that say they carry several subtitle languages
// (MultiSub, Multi-Subs, MSubs, Multiple Subtitle), not "Multi-Audio".
func multiSubRe() *regexp.Regexp {
	return regexp.MustCompile(`(?i)(^|[^a-z0-9])(multi[\s._-]?subs?|msubs?|multiple[\s._-]?sub(title)?s?)([^a-z0-9]|$)`)
}

// SourceSubtitleGuess returns the subtitle languages a release probably has
// from its WEB source, and a label for logs ("CR release"), or nil.
func (r *NameRules) SourceSubtitleGuess(name string) ([]string, string) {
	r = r.orNew()
	tokens := tokenizeName(name)
	web := false
	webTokens := r.webTokens
	for _, t := range tokens {
		if webTokens[t.word] {
			web = true
			break
		}
	}
	if !web {
		return nil, ""
	}
	sourceLanguages := r.sourceLanguages
	for _, t := range tokens {
		if s, ok := sourceLanguages[t.word]; ok {
			return s.langs, s.label
		}
	}
	return nil, ""
}

// MultiSubtitleName tells whether a release name says it has several subtitle
// languages without listing them.
func (r *NameRules) MultiSubtitleName(name string) bool {
	return r.orNew().multiSub.MatchString(name)
}

// sourceGuess is what a release's source promises of the subtitle preference.
func (p TrackPreference) sourceGuess(r *NameRules, name string) trackScore {
	if len(p.Subtitles) == 0 {
		return trackScore{}
	}
	langs, label := r.SourceSubtitleGuess(name)
	best := -1
	for _, l := range langs {
		for i, w := range p.Subtitles {
			if l == w && (best < 0 || i < best) {
				best = i
			}
		}
	}
	if best < 0 {
		return trackScore{}
	}
	return trackScore{value: p.subValue(best), lang: p.Subtitles[best], guess: label}
}
