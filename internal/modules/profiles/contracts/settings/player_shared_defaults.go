package settings

// Garceslab Anime (#393, reviews of #396): the values the TV app and the web player use when
// nobody chose one. Both apps seeded a profile with their whole snapshot, defaults included, so a
// copy equal to one of these is not a choice anybody made. player_shared.go ranks the values: a
// real choice (2) over the current default (1) over a previous default (0), which every profile
// was seeded with before the current one.

import "strings"

const (
	rankPreviousDefault = 0
	rankCurrentDefault  = 1
	rankRealChoice      = 2
)

func currentSubtitleLanguageDefaults() []string {
	return []string{"es-419,spa,es,spanish,eng,en,english"} // TV and web, Spanish first
}

func previousSubtitleLanguageDefaults() []string {
	return []string{
		"eng,en,english", // TV
		"en,eng,english", // web (Seanime's)
		"eng",            // web, upstream until 2025-08
	}
}

func currentAudioLanguageDefaults() []string {
	return []string{
		"jpn,jp,ja,japanese",  // TV
		"jpn,jp,jap,japanese", // web
	}
}

func previousAudioLanguageDefaults() []string {
	return []string{"jpn"} // web, upstream until 2025-12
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

func rankLanguages(v string, current, previous []string) int {
	switch {
	case isOneOfLists(v, current):
		return rankCurrentDefault
	case isOneOfLists(v, previous):
		return rankPreviousDefault
	default:
		return rankRealChoice
	}
}

func rankSubtitleLanguages(v string) int {
	return rankLanguages(v, currentSubtitleLanguageDefaults(), previousSubtitleLanguageDefaults())
}

func rankAudioLanguages(v string) int {
	return rankLanguages(v, currentAudioLanguageDefaults(), previousAudioLanguageDefaults())
}

func rankSkipFiller(v bool) int {
	if v {
		return rankRealChoice
	}
	return rankCurrentDefault
}

func rankTimeZone(v string) int {
	if v == "" {
		return rankCurrentDefault
	}
	return rankRealChoice
}
