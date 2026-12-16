package anilist

import (
	"regexp"
	"strconv"
	"strings"
)

// The season helpers of media_helper.go. They are copies of ValueContainsSeason,
// ValueContainsSpecial and ExtractSeasonNumber in internal/util/comparison/filtering.go
// (contracts can't import internal/util): same patterns, same order, same results. Keep both
// copies in step. The only difference is that a contracts package has no package-level
// variables (docs/architecture/archtest.md), so each pattern is compiled where it is used
// instead of once per process.

const seasonRomanNumeralPattern = `(i{1,3}|iv|vi?i?i?|ix|x)`

// valueContainsSeason is comparison.ValueContainsSeason.
func valueContainsSeason(val string) bool {
	val = strings.ToLower(val)

	if strings.ContainsRune(val, '第') {
		return false
	}
	if valueContainsSpecial(val) {
		return false
	}

	if strings.Contains(val, "season") {
		return true
	}

	if regexp.MustCompile(`\d(st|nd|rd|th) [Ss].*`).MatchString(val) {
		return true
	}

	return false
}

// valueContainsSpecial is comparison.ValueContainsSpecial.
func valueContainsSpecial(val string) bool {
	patterns := []string{
		`(?i)(^|(?P<show>.*?)[ _.\-(]+)(SP|OAV|OVA|OAD|ONA) ?(?P<ep>\d{1,2})(-(?P<ep2>[0-9]{1,3}))? ?(?P<title>.*)$`,
		`(?i)[-._( ](OVA|ONA)[-._) ]`,
		`(?i)[-._ ](S|SP)(?P<season>(0|00))([Ee]\d)`,
		`[-._({[ ]?(OVA|ONA|OAV|OAD)[])}\-._ ]?`,
	}

	for _, pattern := range patterns {
		if regexp.MustCompile(pattern).MatchString(val) {
			return true
		}
	}

	return false
}

// extractSeasonNumber is comparison.ExtractSeasonNumber.
func extractSeasonNumber(val string) int {
	val = strings.ToLower(val)

	// "season X" pattern
	matches := regexp.MustCompile(`season\s*(\d+)`).FindStringSubmatch(val)
	if len(matches) > 1 {
		season, err := strconv.Atoi(matches[1])
		if err == nil {
			return season
		}
	}

	// "SXX" or "S0X" format
	matches = regexp.MustCompile(`\bs0?(\d{1,2})(?:e\d|$|\s|\.)`).FindStringSubmatch(val)
	if len(matches) > 1 {
		season, err := strconv.Atoi(matches[1])
		if err == nil && season > 0 && season < 20 {
			return season
		}
	}

	// Ordinal + season (e.g., "2nd season")
	matches = regexp.MustCompile(`(\d+)(?:st|nd|rd|th)\s+season`).FindStringSubmatch(val)
	if len(matches) > 1 {
		season, err := strconv.Atoi(matches[1])
		if err == nil {
			return season
		}
	}

	// Roman numerals at end of title or before common markers (e.g., "Overlord II", "Title III")
	ignoredRomanNumRegex := regexp.MustCompile(`\b((?:act|arc|chapter|saga|hen|part|cour))[\s._:-]+` + seasonRomanNumeralPattern + `\b`)
	romanVal := ignoredRomanNumRegex.ReplaceAllString(val, `$1`)
	romanPatterns := []*regexp.Regexp{
		regexp.MustCompile(`[\s.]` + seasonRomanNumeralPattern + `(?:\s|$|[:,.]|['\'])`),
		regexp.MustCompile(`[\s.]` + seasonRomanNumeralPattern + `[.\s]*(?:s\d|e\d|part)`),
	}
	for _, re := range romanPatterns {
		matches = re.FindStringSubmatch(romanVal)
		if len(matches) > 1 {
			romanNum := strings.ToLower(matches[1])
			if num, ok := romanToNum(romanNum); ok {
				return num
			}
		}
	}

	// Number at the end of title (e.g., "Konosuba 2", only 2-10 range)
	// Exclude numbers preceded by "part" or "cour" as those indicate parts, not seasons
	matches = regexp.MustCompile(`(?:^|\s)(\d{1,2})\s*$`).FindStringSubmatch(val)
	if len(matches) > 1 {
		// check if preceded by "part" or "cour"
		if !regexp.MustCompile(`(?:part|cour|specials?|sp|movie|ova|ona|oad)\s*\d{1,2}\s*$`).MatchString(val) {
			season, err := strconv.Atoi(matches[1])
			if err == nil && season >= 2 && season <= 10 {
				return season
			}
		}
	}

	// Japanese season indicators (e.g., "2期")
	matches = regexp.MustCompile(`(?:第)?(\d+)\s*期`).FindStringSubmatch(val)
	if len(matches) > 1 {
		season, err := strconv.Atoi(matches[1])
		if err == nil {
			return season
		}
	}

	// Written-out ordinal seasons (e.g., "Second Season", "Third Season")
	matches = regexp.MustCompile(`(?i)\b(first|second|third|fourth|fifth|sixth|seventh|eighth|ninth|tenth)\s+season\b`).FindStringSubmatch(val)
	if len(matches) > 1 {
		ordinalWord := strings.ToLower(matches[1])
		if num, ok := ordinalWordToNum(ordinalWord); ok {
			return num
		}
	}

	return -1
}

// romanToNum is the romanToNum map of comparison.
func romanToNum(s string) (int, bool) {
	switch s {
	case "ii":
		return 2, true
	case "iii":
		return 3, true
	case "iv":
		return 4, true
	case "v":
		return 5, true
	case "vi":
		return 6, true
	case "vii":
		return 7, true
	case "viii":
		return 8, true
	case "ix":
		return 9, true
	}
	return 0, false
}

// ordinalWordToNum is the ordinalWordToNum map of comparison.
func ordinalWordToNum(s string) (int, bool) {
	switch s {
	case "first":
		return 1, true
	case "second":
		return 2, true
	case "third":
		return 3, true
	case "fourth":
		return 4, true
	case "fifth":
		return 5, true
	case "sixth":
		return 6, true
	case "seventh":
		return 7, true
	case "eighth":
		return 8, true
	case "ninth":
		return 9, true
	case "tenth":
		return 10, true
	}
	return 0, false
}
