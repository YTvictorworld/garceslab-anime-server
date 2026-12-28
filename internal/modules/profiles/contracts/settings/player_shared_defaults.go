package settings

// Garceslab Anime (#393, reviews of #396): the values the TV app and the web player use when
// nobody chose one, per device. Both apps seeded a profile with their whole snapshot, defaults
// included, so a copy equal to one of its own device's defaults is not a choice anybody made.
// player_shared.go ranks the values: a real choice (2) over the current default (1) over a
// previous default (0). A value is ranked against the defaults of the device it came from: the
// TV's hand-typed "eng" is a real choice even though "eng" was once a web default.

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

// listsFor are the defaults a value from origin is ranked against: its device's; a value a new
// client wrote ("shared") is a default only when it is a current default of either device; a value
// of unknown origin (saved before origins were kept) against every list.
func listsFor(origin string, tv, web defaultLists) defaultLists {
	switch origin {
	case originTV:
		return tv
	case originWeb:
		return web
	case originShared:
		return defaultLists{current: append(append([]string{}, tv.current...), web.current...)}
	default:
		return defaultLists{
			current:  append(append([]string{}, tv.current...), web.current...),
			previous: append(append([]string{}, tv.previous...), web.previous...),
		}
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

func rankSubtitleLanguages(origin string) func(string) int {
	return listsFor(origin, tvSubtitleDefaults(), webSubtitleDefaults()).rank
}

func rankAudioLanguages(origin string) func(string) int {
	return listsFor(origin, tvAudioDefaults(), webAudioDefaults()).rank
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
