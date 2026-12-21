package lang

import "strings"

// baseTable maps a canonical language key (ISO 639-1) to the codes and names that mean it:
// ISO 639-2/B and /T codes, IETF tags and names in English and in the language itself. It is
// the same table as the releases module's track probe (TestBaseKeyMatchesTrackProbe keeps them
// in step); the domain may not import it.
func baseTable() map[string][]string {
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

// BaseKey turns a language code, IETF tag or name into its canonical key ("es-419", "spa",
// "Español" → "es"). The region subtag is dropped. An unknown value comes back lower-cased,
// without its region.
func BaseKey(value string) string {
	v := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(value, "_", "-")))
	if v == "" {
		return ""
	}
	for key, aliases := range baseTable() {
		for _, a := range aliases {
			if a == v {
				return key
			}
		}
	}
	if i := strings.IndexByte(v, '-'); i > 0 {
		head := v[:i]
		for key, aliases := range baseTable() {
			for _, a := range aliases {
				if a == head {
					return key
				}
			}
		}
		return head
	}
	return v
}
