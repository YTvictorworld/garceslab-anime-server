// Package assfmt splits the subtitle lines Matroska stores for ASS and SSA tracks into their
// fields, by the track's own [Events] Format line.
//
// Matroska stores each event as "ReadOrder," followed by the Format's fields without Start and
// End (the block's timestamps hold them). Most tracks use the standard Format (Layer, Start, End,
// Style, Name, MarginL, MarginR, MarginV, Effect, Text), but older ones list fewer fields, e.g.
// "Layer, Start, End, Style, Text": their lines are "ReadOrder,Layer,Style,Text". Assuming the
// standard layout dropped or garbled every line of such tracks.
package assfmt

import (
	"strings"
)

// DefaultASSFormat and DefaultSSAFormat are the standard [Events] Format fields (lower case),
// used when the track's header has none.
func DefaultASSFormat() []string {
	return []string{"layer", "start", "end", "style", "name", "marginl", "marginr", "marginv", "effect", "text"}
}

func DefaultSSAFormat() []string {
	return []string{"marked", "start", "end", "style", "name", "marginl", "marginr", "marginv", "effect", "text"}
}

// EventFormat returns the field names (lower case, trimmed) of the [Events] section's Format line
// in a track's header (its CodecPrivate), or nil when there is none.
func EventFormat(header string) []string {
	lines := strings.Split(strings.ReplaceAll(header, "\r\n", "\n"), "\n")
	inEvents := false
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "[") {
			inEvents = strings.EqualFold(line, "[Events]")
			continue
		}
		if !inEvents {
			continue
		}
		if len(line) >= 7 && strings.EqualFold(line[:7], "format:") {
			var out []string
			for _, f := range strings.Split(line[7:], ",") {
				if f = strings.ToLower(strings.TrimSpace(f)); f != "" {
					out = append(out, f)
				}
			}
			if len(out) == 0 {
				return nil
			}
			return out
		}
	}
	return nil
}

// BlockFields is what a stored line holds: "readorder", then format without start and end.
func BlockFields(format []string) []string {
	out := []string{"readorder"}
	for _, f := range format {
		if f == "start" || f == "end" {
			continue
		}
		out = append(out, f)
	}
	return out
}

// Split splits a stored line by the block fields (BlockFields): every field before "text" by
// name (lower case), and the text: the rest of the line, commas included. A line with fewer
// fields than expected is never dropped: its last field is its text. A trailing NUL (some muxers
// end lines with one) is removed.
func Split(line string, blockFields []string) (fields map[string]string, text string) {
	line = strings.TrimRight(line, "\x00")
	textAt := len(blockFields) - 1
	for i, f := range blockFields {
		if f == "text" {
			textAt = i
			break
		}
	}
	fields = make(map[string]string, textAt)
	if textAt < 0 {
		return fields, line
	}
	parts := strings.SplitN(line, ",", textAt+1)
	if len(parts) < textAt+1 {
		// Fewer fields than the format says: the last one is the text.
		for i := 0; i < len(parts)-1; i++ {
			fields[blockFields[i]] = parts[i]
		}
		return fields, parts[len(parts)-1]
	}
	for i := 0; i < textAt; i++ {
		fields[blockFields[i]] = parts[i]
	}
	return fields, parts[textAt]
}

// SplitTrackLine splits a stored line of a track with this header and codec ("S_TEXT/ASS" or
// "S_TEXT/SSA"): by the header's Format, else the codec's standard one.
func SplitTrackLine(line, header, codecID string) (map[string]string, string) {
	format := EventFormat(header)
	if format == nil {
		format = DefaultASSFormat()
		if strings.EqualFold(codecID, "S_TEXT/SSA") {
			format = DefaultSSAFormat()
		}
	}
	return Split(line, BlockFields(format))
}
