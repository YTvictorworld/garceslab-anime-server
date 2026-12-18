package matching

// The content type a file name says (OVA, special, movie, creditless), used by the matcher. It
// was in the scanner's title_normalization.go; the title normalization itself is now
// internal/util/titlenorm (refactor step S-14).

import (
	"regexp"
	"seanime/internal/releases/localfile"
	"seanime/internal/util/comparison"
)

type fileFormatType int

const (
	fileFormatUnknown fileFormatType = iota
	fileFormatOVA
	fileFormatSpecial
	fileFormatMovie
	fileFormatNC
)

func fileOVARegex() *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:\b|_|\d)(?:OVA|OAD|OAV)\s*\d*(?:\b|_)`)
}
func fileSpecialRegex() *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:\b|_)(?:SP|Specials?)\s*\d*(?:\b|_)`)
}
func fileMovieRegex() *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:\b|_)(?:Movie|Film|Gekijouban|Gekijō|Gekijyou)(?:\b|_)`)
}
func extrasFolderRegex() *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:^|[/\\])(Extras?|Specials?)(?:[/\\]|$)`)
}

// getFileFormatType detects the content format type from the filename and folder path.
// Only the filename bc folder names are too unreliable
func getFileFormatType(lf *localfile.LocalFile) fileFormatType {
	name := lf.Name
	path := lf.Path

	if comparison.ValueContainsNC(name) {
		return fileFormatNC
	}
	if fileOVARegex().MatchString(name) {
		return fileFormatOVA
	}
	if fileSpecialRegex().MatchString(name) {
		return fileFormatSpecial
	}
	if fileMovieRegex().MatchString(name) {
		return fileFormatMovie
	}
	if extrasFolderRegex().MatchString(path) {
		return fileFormatSpecial
	}

	return fileFormatUnknown
}
