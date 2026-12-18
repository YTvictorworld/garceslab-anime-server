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
	stops := string([]byte{close, '\n'})
	var b strings.Builder
	b.Grow(len(text))
	for {
		start := strings.IndexByte(text, open)
		if start < 0 {
			b.WriteString(text)
			return b.String()
		}
		b.WriteString(text[:start])
		// The shortest match ends at the first close before a line break.
		end := strings.IndexAny(text[start+1:], stops)
		if end < 0 {
			// No close before the end: no open from here on can match.
			b.WriteString(text[start:])
			return b.String()
		}
		stop := start + 1 + end
		if text[stop] == close {
			text = text[stop+1:]
			continue
		}
		// A line break first: there is no close between this open and it, so no open before it
		// can match either. Keep that part as it is and go on after the line break, so each byte
		// is looked at once (a line of many opens without a close stays linear).
		b.WriteString(text[start : stop+1])
		text = text[stop+1:]
	}
}
