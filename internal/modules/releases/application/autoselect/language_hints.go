package autoselect

// Garceslab Anime: subtitle-language hints from release names (#54).
//
// Some release names say which subtitle language they carry
// ("[kotopi] Show - 08 (WEB 1080p) (sub. español)"). That is known instantly,
// without a download, so it is also usable for releases TorBox hasn't cached
// yet (which can't be probed). The parser is conservative: a hint is a strong
// signal, but a probe (the real tracks) always overrides it.

import (
	"regexp"
	"strings"
	"unicode"
)

type nameToken struct {
	word      string
	inBracket bool
}

// The functions below build the word lists and regular expressions of the hints; NewNameRules
// calls them once (NameRules).

// The start of the technical part of a name (resolution, source, SxxEyy).
func hintTailRe() *regexp.Regexp {
	return regexp.MustCompile(`^(\d{3,4}p|s\d{1,2}e\d{1,4}|web|webrip|webdl|bluray|bdrip|bd|hdtv|dvd|dvdrip|x264|x265|hevc|avc)$`)
}

// "sub", "subs", "subtitles", "subtitulado", ... followed or preceded by a
// language: "sub. español", "Spanish Subs", "ENG SUB".
func hintSubWords() map[string]bool {
	return map[string]bool{
		"sub": true, "subs": true, "subbed": true, "subtitle": true, "subtitles": true, "subtitled": true,
		"subtitulado": true, "subtitulada": true, "subtitulos": true, "subtítulos": true,
		"legendado": true, "legendas": true,
	}
}

// Tokens that mean "subtitled in X" on their own.
func hintSubTokens() map[string]string {
	return map[string]string{
		"vose":   "es", // versión original subtitulada en español
		"vostfr": "fr",
		"esub":   "en", // ToonsHub's "ESub" (English subtitles)
		"engsub": "en",
		"espsub": "es",
	}
}

// Explicit IETF Spanish tags: es-419, es-LA, es-MX, es-ES.
func hintSpanishTagRe() *regexp.Regexp {
	return regexp.MustCompile(`(?i)(^|[^a-z0-9])es[-_](419|la|mx|es)([^a-z0-9]|$)`)
}

// Short Spanish markers counted on their own (in brackets or after the
// episode/resolution part of the name only): ESP, SPA, LAT, CAST.
func hintShortSpanish() map[string]bool {
	return map[string]bool{"esp": true, "spa": true, "lat": true, "cast": true}
}

// Words that mark several subtitle languages: the name says nothing about
// which ones, so it is unknown (MultiSub, Multi-Subs, MSubs, Multiple Subtitle).
func hintMultiRe() *regexp.Regexp {
	return regexp.MustCompile(`(?i)(^|[^a-z0-9])(multi[\s._-]?subs?|multisubs?|msubs?|multi|multiple)([^a-z0-9]|$)`)
}

// Words that make a bare language name more likely to be the audio
// ("Dual Audio Latino", "Castellano Dub"): then only explicit subtitle
// markers count.
func hintDubWords() map[string]bool {
	return map[string]bool{
		"dub": true, "dubbed": true, "dual": true, "audio": true, "doblaje": true, "doblado": true, "doblada": true, "dublado": true,
	}
}

// tokenizeName splits a release name into lowercase words (letters and
// digits), noting which are inside (), [] or {}.
func tokenizeName(name string) []nameToken {
	var out []nameToken
	depth := 0
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, nameToken{word: string(cur), inBracket: depth > 0})
			cur = cur[:0]
		}
	}
	for _, r := range strings.ToLower(name) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			cur = append(cur, r)
			continue
		case r == '(' || r == '[' || r == '{':
			flush()
			depth++
			continue
		case r == ')' || r == ']' || r == '}':
			flush()
			if depth > 0 {
				depth--
			}
			continue
		}
		flush()
	}
	flush()
	return out
}

// hintLanguage returns the canonical language of a word used next to a
// subtitle marker ("español", "spanish", "spa", "eng"), or "". Two-letter codes
// are left out: "sub it" or "sub de" are too ambiguous.
func (r *NameRules) hintLanguage(word string) string {
	if len([]rune(word)) < 3 {
		return ""
	}
	key := r.langs.Normalize(word)
	if _, ok := r.langs.LanguageName(key); !ok {
		return ""
	}
	return key
}

// SubtitleHints returns the subtitle languages a release name says it has
// (canonical keys, in order of appearance). A name marked as multi-subtitle
// without listing them gives nil: unknown, not "every language".
func (r *NameRules) SubtitleHints(name string) []string {
	r = r.orNew()
	if name == "" || r.hintMulti.MatchString(name) {
		return nil
	}
	tokens := tokenizeName(name)
	var out []string
	add := func(key string) {
		if key == "" || key == "ja" { // Japanese is the audio of almost every release
			return
		}
		for _, k := range out {
			if k == key {
				return
			}
		}
		out = append(out, key)
	}

	tailRe, dubWords, subWords, subTokens, shortSpanish := r.hintTail, r.hintDubWords, r.hintSubWords, r.hintSubTokens, r.hintShortSpanish
	tail := len(tokens)
	dubContext := false
	for i, t := range tokens {
		if tail == len(tokens) && tailRe.MatchString(t.word) {
			tail = i
		}
		if dubWords[t.word] {
			dubContext = true
		}
	}

	for i, t := range tokens {
		// Explicit subtitle markers count anywhere.
		if subWords[t.word] {
			if i > 0 {
				add(r.hintLanguage(tokens[i-1].word))
			}
			for j := i + 1; j < len(tokens) && j <= i+2; j++ {
				if key := r.hintLanguage(tokens[j].word); key != "" {
					add(key)
					break
				}
			}
			continue
		}
		if key, ok := subTokens[t.word]; ok {
			add(key)
			continue
		}
		// Bare language names only in brackets or in the technical part of the
		// name (never in the show title: "Latino" or "Spanish" can be a word of
		// it), and not when the name talks about the audio.
		if dubContext || (!t.inBracket && i < tail) {
			continue
		}
		if shortSpanish[t.word] {
			add("es")
			continue
		}
		if len([]rune(t.word)) > 3 {
			add(r.hintLanguage(t.word))
		}
	}
	if !dubContext && r.hintSpanishTag.MatchString(name) {
		add("es")
	}
	return out
}

// hintScore is what a release name promises of the subtitle preference: the
// most preferred hinted language, marked as hinted (not seen in the tracks).
func (p TrackPreference) hintScore(r *NameRules, name string) trackScore {
	if len(p.Subtitles) == 0 {
		return trackScore{}
	}
	best := -1
	for _, h := range r.SubtitleHints(name) {
		for i, w := range p.Subtitles {
			if h == w && (best < 0 || i < best) {
				best = i
			}
		}
	}
	if best < 0 {
		return trackScore{}
	}
	return trackScore{value: p.subValue(best), lang: p.Subtitles[best], hinted: true}
}

// promoteHinted moves releases whose name hints at a preferred subtitle
// language up the ranked list, past releases with a weaker (or no) hint, but
// never past a release of a better resolution: a hint can't make a lower
// resolution win. Without hints the order is unchanged.
func promoteHinted(r *NameRules, candidates []*candidate, subtitles []string, resScore func(*candidate) int) {
	if len(subtitles) == 0 || len(candidates) < 2 {
		return
	}
	r = r.orNew()
	pref := TrackPreference{Subtitles: subtitles}
	hint := make(map[*candidate]int, len(candidates))
	any := false
	for _, c := range candidates {
		hint[c] = pref.hintScore(r, c.torrent.Name).value
		any = any || hint[c] > 0
	}
	if !any {
		return
	}
	for i := 1; i < len(candidates); i++ {
		c := candidates[i]
		j := i
		for j > 0 {
			prev := candidates[j-1]
			if resScore(prev) > resScore(c) || hint[prev] >= hint[c] {
				break
			}
			candidates[j] = prev
			j--
		}
		candidates[j] = c
	}
}
