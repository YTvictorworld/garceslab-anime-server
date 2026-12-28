package settings

// Garceslab Anime (#393): the values the TV app and the web player used when nobody chose one.
// Both apps seeded a profile with their whole snapshot, defaults included, so when old data is
// moved to the shared section (player_shared.go) a copy equal to a default is not a choice
// anybody made. The values are ranked: a real choice (2) over a current default (1) over a
// previous default (0), against every device's lists (old data doesn't say which device a value
// came from last).

import "strings"

const (
	rankPreviousDefault = 0
	rankCurrentDefault  = 1
	rankRealChoice      = 2
)

type defaultLists struct{ current, previous []string }

// Subtitle languages.
func tvSubtitleDefaults() defaultLists {
	return defaultLists{
		current:  []string{"es-419,spa,es,spanish,eng,en,english"},
		previous: []string{"eng,en,english"}, // before the Spanish-first default
	}
}

func webSubtitleDefaults() defaultLists {
	return defaultLists{
		current: []string{"es-419,spa,es,spanish,eng,en,english"},
		previous: []string{
			"en,eng,english", // 2025-12-05 until the Spanish-first default
			"en,eng",         // 2025-10-19 to 2025-12-05
			"eng",            // 2025-08-07 to 2025-10-19
		},
	}
}

// Audio languages.
func tvAudioDefaults() defaultLists {
	return defaultLists{current: []string{"jpn,jp,ja,japanese"}}
}

func webAudioDefaults() defaultLists {
	return defaultLists{
		current: []string{"jpn,jp,jap,japanese"},
		previous: []string{
			"jpn,jp,jap", // 2025-10-19 to 2025-12
			"jpn",        // until 2025-10-19
		},
	}
}

// allLists are every device's defaults: old data doesn't say which device a value came from
// last, so a value equal to any device's default counts as that default.
func allLists(tv, web defaultLists) defaultLists {
	return defaultLists{
		current:  append(append([]string{}, tv.current...), web.current...),
		previous: append(append([]string{}, tv.previous...), web.previous...),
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

func (d defaultLists) rank(v string) int {
	switch {
	case isOneOfLists(v, d.current):
		return rankCurrentDefault
	case isOneOfLists(v, d.previous):
		return rankPreviousDefault
	default:
		return rankRealChoice
	}
}

func rankSubtitleLanguages(v string) int {
	return allLists(tvSubtitleDefaults(), webSubtitleDefaults()).rank(v)
}

func rankAudioLanguages(v string) int {
	return allLists(tvAudioDefaults(), webAudioDefaults()).rank(v)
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
