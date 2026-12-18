package videocore

import "strings"

// stripDelimited removes every shortest open…close span that doesn't cross a line break, as
// regexp.MustCompile(`\{.*?\}`).ReplaceAllString(text, "") did for braces (and `<.*?>` for tags).
// The regular expressions were package variables until the playback module (refactor step S-15
// (c)), which keeps no package-level state; this does the same without building them per call.
func stripDelimited(text string, open, close byte) string {
	if strings.IndexByte(text, open) < 0 {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	i := 0
	for i < len(text) {
		c := text[i]
		if c == open {
			// The shortest match ends at the first close before a line break.
			if end := strings.IndexAny(text[i+1:], string([]byte{close, '\n'})); end >= 0 && text[i+1+end] == close {
				i += end + 2
				continue
			}
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}
