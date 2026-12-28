package settings

// Garceslab Anime (#393, review of #396): the values the TV app and the web player use when nobody
// chose one. Both apps seeded a profile with their whole snapshot, defaults included, so a copy
// equal to one of these is not a choice anybody made (player_shared.go uses them to let a real
// choice on the other device win). The lists include the previous defaults (English only), which
// every profile was seeded with before the Spanish-first default.

import "strings"

func defaultSubtitleLanguageLists() []string {
	return []string{
		"es-419,spa,es,spanish,eng,en,english", // TV and web, Spanish first
		"eng,en,english",                       // TV, previous
		"en,eng,english",                       // web, previous (Seanime's)
	}
}

func defaultAudioLanguageLists() []string {
	return []string{
		"jpn,jp,ja,japanese",  // TV
		"jpn,jp,jap,japanese", // web
	}
}

// normalisedLanguageList compares lists the way the apps do: ignoring case and spaces.
func normalisedLanguageList(v string) string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ",")
}

func isOneOfLists(v string, lists []string) bool {
	n := normalisedLanguageList(v)
	for _, l := range lists {
		if n == l {
			return true
		}
	}
	return false
}

func isDefaultSubtitleLanguages(v string) bool {
	return isOneOfLists(v, defaultSubtitleLanguageLists())
}
func isDefaultAudioLanguages(v string) bool { return isOneOfLists(v, defaultAudioLanguageLists()) }
func isDefaultSkipFiller(v bool) bool       { return !v }
func isDefaultTimeZone(v string) bool       { return v == "" }
