// Package trackprobe reads the track list (audio and subtitle languages) of a
// remote MKV file by fetching only its header with HTTP Range requests
// (Garceslab Anime: subtitle-aware debrid auto-select).
package trackprobe

import (
	"strings"
	"unicode"
)

// languageTable maps a canonical language key (ISO 639-1) to the codes and
// names that mean it: ISO 639-2/B and /T codes, IETF tags and names in English
// and in the language itself. Region subtags (es-419, pt-BR) are stripped
// before the lookup.
func languageTable() map[string][]string {
	return map[string][]string{
		"es": {"es", "spa", "esp", "spanish", "español", "espanol", "castellano", "castilian", "latino", "latin american", "latinoamericano", "latinoamérica", "latinoamerica", "latam"},
		"en": {"en", "eng", "english", "inglés", "ingles"},
		"pt": {"pt", "por", "portuguese", "português", "portugues", "brazilian", "brasileiro"},
		"fr": {"fr", "fre", "fra", "french", "français", "francais"},
		"de": {"de", "ger", "deu", "german", "deutsch"},
		"it": {"it", "ita", "italian", "italiano"},
		"ja": {"ja", "jpn", "jp", "japanese", "日本語"},
		"ru": {"ru", "rus", "russian", "русский"},
		"ar": {"ar", "ara", "arabic", "العربية"},
		"zh": {"zh", "chi", "zho", "chinese", "中文", "mandarin", "cantonese"},
		"ko": {"ko", "kor", "korean", "한국어"},
		"pl": {"pl", "pol", "polish", "polski"},
		"tr": {"tr", "tur", "turkish", "türkçe"},
		"id": {"id", "ind", "indonesian", "bahasa indonesia"},
		"th": {"th", "tha", "thai"},
		"vi": {"vi", "vie", "vietnamese", "tiếng việt"},
		"hi": {"hi", "hin", "hindi"},
		"nl": {"nl", "dut", "nld", "dutch", "nederlands"},
		"ms": {"ms", "may", "msa", "malay"},
		"uk": {"uk", "ukr", "ukrainian"},
	}
}

// Languages is the language table with its lookups (canonical key by alias, the names looked for
// inside a track name), built once by NewLanguages and shared: modules keep no package-level
// variables, and rebuilding the maps on every call made the auto-select's ranking ten times
// slower. It is read-only after NewLanguages, so it is safe for concurrent use. A nil
// *Languages works too (it builds a table for that call: tests, one-off callers).
type Languages struct {
	// table maps a canonical key to its aliases (languageTable).
	table map[string][]string
	// aliasToKey is table inverted.
	aliasToKey map[string]string
	// nameWords are the aliases that are looked for as words inside a track name
	// ("Spanish (Latin America)", "Español [Castellano]"). Two- and three-letter codes are left
	// out: they would match too much ("it", "de", "lat").
	nameWords map[string]string
}

// NewLanguages builds the language table and its lookups.
func NewLanguages() *Languages {
	l := &Languages{table: languageTable(), aliasToKey: make(map[string]string), nameWords: make(map[string]string)}
	for key, aliases := range l.table {
		for _, a := range aliases {
			l.aliasToKey[a] = key
		}
	}
	for alias, key := range l.aliasToKey {
		if len([]rune(alias)) > 3 {
			l.nameWords[alias] = key
		}
	}
	return l
}

// orNew is l, or a new table when l is nil.
func (l *Languages) orNew() *Languages {
	if l != nil {
		return l
	}
	return NewLanguages()
}

// Normalize turns a language code, IETF tag or name into its canonical key
// ("spa", "es-419", "Español" -> "es"). Unknown values are returned lowercased
// and trimmed; "" and "und" give "".
func (l *Languages) Normalize(value string) string {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" || v == "und" || v == "unk" || v == "zxx" || v == "mul" {
		return ""
	}
	aliasToKey := l.orNew().aliasToKey
	if key, ok := aliasToKey[v]; ok {
		return key
	}
	// IETF tag: language subtag first (es-419, pt_BR, zh-Hant).
	if i := strings.IndexAny(v, "-_"); i > 0 {
		if key, ok := aliasToKey[v[:i]]; ok {
			return key
		}
	}
	return v
}

// LanguagesInName returns the languages named in a track name, in order
// ("Spanish (Latin America)" -> ["es"]). It only knows full names, not codes.
func (l *Languages) LanguagesInName(name string) []string {
	lower := strings.ToLower(name)
	if lower == "" {
		return nil
	}
	words := strings.FieldsFunc(lower, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	var out []string
	add := func(key string) {
		for _, k := range out {
			if k == key {
				return
			}
		}
		out = append(out, key)
	}
	nameWords := l.orNew().nameWords
	for i, w := range words {
		if key, ok := nameWords[w]; ok {
			add(key)
			continue
		}
		// Two-word names ("latin american", "bahasa indonesia").
		if i+1 < len(words) {
			if key, ok := nameWords[w+" "+words[i+1]]; ok {
				add(key)
			}
		}
	}
	return out
}

// TrackLanguages returns the canonical languages of a track from its
// LanguageIETF, Language and Name. LanguageIETF wins over Language (Matroska
// defaults Language to "eng" when the element is missing); languages named in
// the track name are added after it.
func (l *Languages) TrackLanguages(language, languageIETF, name string) []string {
	l = l.orNew()
	var out []string
	add := func(key string) {
		if key == "" {
			return
		}
		for _, k := range out {
			if k == key {
				return
			}
		}
		out = append(out, key)
	}
	if ietf := l.Normalize(languageIETF); ietf != "" {
		add(ietf)
	} else {
		add(l.Normalize(language))
	}
	for _, k := range l.LanguagesInName(name) {
		add(k)
	}
	return out
}

// ParseList parses a comma-separated preference ("spa, es, spanish") into
// canonical keys, deduplicated, in order.
func (l *Languages) ParseList(s string) []string {
	l = l.orNew()
	var out []string
	for _, part := range strings.Split(s, ",") {
		key := l.Normalize(part)
		if key == "" {
			continue
		}
		dup := false
		for _, k := range out {
			if k == key {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, key)
		}
	}
	return out
}

// Code3 returns the three-letter code of a canonical key ("es" -> "spa"), for
// logs and status texts. Unknown keys are returned as they are.
func (l *Languages) Code3(key string) string {
	for _, a := range l.orNew().table[key] {
		if len(a) == 3 && a == strings.ToLower(a) && isASCII(a) {
			return a
		}
	}
	return key
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
	}
	return true
}

// LanguageName returns the English name of a canonical key ("es" ->
// "Spanish"), for logs and status texts; ok is false for an unknown key.
func (l *Languages) LanguageName(key string) (name string, ok bool) {
	for _, a := range l.orNew().table[key] {
		if len(a) > 3 && isASCII(a) {
			return strings.ToUpper(a[:1]) + a[1:], true
		}
	}
	return key, false
}
