package domain

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"seanime/internal/modules/subtranslate/domain/markers"
)

// Line breaking (plan §4.6): at most 42 characters per row and two rows.
const (
	MaxRowChars = 42
	MaxRows     = 2
)

// BreakLine adds one ⟦N⟧ to a masked translation whose visible text is longer than one row,
// at the space nearest the middle, preferring a space after punctuation and never leaving a
// short word ("de", "y") alone at the end of the first row. A text that already has a break
// (the model placed one) or fits in a row is returned as it is.
func BreakLine(masked string) string {
	if strings.Contains(masked, markers.Break) {
		return masked
	}
	visible := utf8.RuneCountInString(markers.Plain(masked))
	if visible <= MaxRowChars {
		return masked
	}
	// Candidate break points: spaces outside placeholders, with the visible offset.
	type cand struct {
		byteAt  int
		visAt   int
		punct   bool
		shortLW bool
	}
	var cands []cand
	vis := 0
	inPH := false
	prevWordStart := 0
	for i, r := range masked {
		switch {
		case r == '⟦':
			inPH = true
			continue
		case r == '⟧':
			inPH = false
			continue
		case inPH:
			continue
		}
		if r == ' ' {
			before := strings.TrimRight(masked[:i], " ")
			prevWord := strings.ToLower(strings.TrimSpace(markers.Plain(masked[prevWordStart:i])))
			punct := strings.HasSuffix(before, ",") || strings.HasSuffix(before, ".") || strings.HasSuffix(before, "?") ||
				strings.HasSuffix(before, "!") || strings.HasSuffix(before, ";") || strings.HasSuffix(before, ":") || strings.HasSuffix(before, "…")
			cands = append(cands, cand{byteAt: i, visAt: vis, punct: punct, shortLW: utf8.RuneCountInString(prevWord) <= 2})
			prevWordStart = i + 1
		}
		vis++
	}
	if len(cands) == 0 {
		return masked
	}
	mid := visible / 2
	best, bestScore := -1, 1<<30
	for i, c := range cands {
		d := c.visAt - mid
		if d < 0 {
			d = -d
		}
		score := d * 4
		if c.punct {
			score -= 24
		}
		if c.shortLW {
			score += 40
		}
		if score < bestScore {
			best, bestScore = i, score
		}
	}
	c := cands[best]
	return strings.TrimRight(masked[:c.byteAt], " ") + markers.Break + strings.TrimLeft(masked[c.byteAt:], " ")
}

// MayBreak reports whether a line may be re-broken: dialogue without its own position or
// alignment (a sign keeps its layout).
func MayBreak(codec string, l Line) bool {
	if !IsASSCodec(codec) {
		return true
	}
	if Classify(codec, l) != KindDialogue {
		return false
	}
	return !strings.Contains(l.Text, `\pos(`) && !strings.Contains(l.Text, `\an`) && !strings.Contains(l.Text, `\move(`)
}

// GapStyle is put in front of a source line shown inside the generated track while its
// translation is not ready (A3.4): italic, about 70 % opacity, same style and position.
const GapStyle = `{\i1\alpha&H50&}`

// GapLine is the text of a source line shown in a gap of the generated track. The leading
// tags (position, alignment) stay first. Only the generated track ever shows it.
func GapLine(codec string, text string) string {
	if !IsASSCodec(codec) {
		return "<i>" + text + "</i>"
	}
	m := Mask(codec, text)
	return m.Prefix + GapStyle + strings.TrimPrefix(text, m.Prefix)
}

// HeaderInfo is what the output header says about the translation.
type HeaderInfo struct {
	Model      string
	SourceName string // "inglés"
	Date       time.Time
}

// TranslatedHeader annotates an ASS header ([Script Info] … [V4+ Styles] …, the track's
// CodecPrivate): a comment line with the model, the date and the source language, and
// "(traducción automática)" after the title. Styles, PlayRes and YCbCr Matrix are kept, so
// signs stay where they were. An empty header gets a minimal one.
func TranslatedHeader(header string, info HeaderInfo) string {
	if strings.TrimSpace(header) == "" {
		header = DefaultASSHeader()
	}
	eol := "\n"
	if strings.Contains(header, "\r\n") {
		eol = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(header, "\r\n", "\n"), "\n")
	comment := fmt.Sprintf("; Traducción automática (%s, %s) desde %s", info.Model, info.Date.UTC().Format("2006-01-02"), info.SourceName)
	var out []string
	titled := false
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(strings.ToLower(t), "title:") && !strings.Contains(t, "(traducción automática)") {
			l = strings.TrimRight(l, " ") + " (traducción automática)"
			titled = true
		}
		out = append(out, l)
		if strings.EqualFold(t, "[script info]") {
			out = append(out, comment)
		}
	}
	if !titled {
		for i, l := range out {
			if strings.EqualFold(strings.TrimSpace(l), "[script info]") {
				out = append(out[:i+2], append([]string{"Title: (traducción automática)"}, out[i+2:]...)...)
				break
			}
		}
	}
	return strings.Join(out, eol)
}

// DefaultASSHeader is the header of an ASS file made from an SRT source.
func DefaultASSHeader() string {
	return "[Script Info]\nScriptType: v4.00+\nPlayResX: 384\nPlayResY: 288\n\n[V4+ Styles]\n" +
		"Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n" +
		"Style: Default,Arial,20,&H00FFFFFF,&H000000FF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,2,0,2,10,10,10,1\n"
}

// ASSTime is H:MM:SS.cc.
func ASSTime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	cs := int64(d / (10 * time.Millisecond))
	return fmt.Sprintf("%d:%02d:%02d.%02d", cs/360000, (cs/6000)%60, (cs/100)%60, cs%100)
}

// SRTTime is HH:MM:SS,mmm.
func SRTTime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	ms := int64(d / time.Millisecond)
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, (ms/60000)%60, (ms/1000)%60, ms%1000)
}

// standardEventsFormat is the [Events] Format of the Dialogue lines BuildASS writes.
const standardEventsFormat = "Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text"

// BuildASS writes an ASS script: the header and one Dialogue per line, in read order. The
// Dialogue lines always have the standard fields, so the header's own [Events] Format line is
// replaced by the standard one (a source track with "Format: Layer, Start, End, Style, Text"
// kept its line, and players read the translated lines' fields as text).
func BuildASS(header string, lines []Line) []byte {
	var b strings.Builder
	h := strings.TrimRight(strings.ReplaceAll(header, "\r\n", "\n"), "\n")
	hasEvents, hasFormat, inEvents, eventsAt := false, false, false, -1
	hl := strings.Split(h, "\n")
	for i, l := range hl {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") {
			inEvents = strings.EqualFold(t, "[events]")
			if inEvents && !hasEvents {
				hasEvents, eventsAt = true, i
			}
			continue
		}
		if inEvents && len(t) >= 7 && strings.EqualFold(t[:7], "format:") {
			hl[i], hasFormat = standardEventsFormat, true
		}
	}
	if hasEvents && !hasFormat {
		hl = append(hl[:eventsAt+1], append([]string{standardEventsFormat}, hl[eventsAt+1:]...)...)
	}
	h = strings.Join(hl, "\n")
	b.WriteString(h)
	b.WriteString("\n")
	if !hasEvents {
		b.WriteString("\n[Events]\n" + standardEventsFormat + "\n")
	}
	sorted := append([]Line(nil), lines...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].ReadOrder < sorted[j].ReadOrder })
	for _, l := range sorted {
		style := l.Style
		if style == "" {
			style = "Default"
		}
		text := strings.NewReplacer("\r\n", `\N`, "\n", `\N`, "\r", "").Replace(l.Text)
		fmt.Fprintf(&b, "Dialogue: %d,%s,%s,%s,%s,%d,%d,%d,%s,%s\n", l.Layer, ASSTime(l.Start), ASSTime(l.End), style, l.Name,
			l.MarginL, l.MarginR, l.MarginV, l.Effect, text)
	}
	return []byte(b.String())
}

// BuildSRT writes an SRT file, cues in time order.
func BuildSRT(lines []Line) []byte {
	sorted := append([]Line(nil), lines...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Start != sorted[j].Start {
			return sorted[i].Start < sorted[j].Start
		}
		return sorted[i].ReadOrder < sorted[j].ReadOrder
	})
	var b strings.Builder
	for i, l := range sorted {
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", i+1, SRTTime(l.Start), SRTTime(l.End), strings.ReplaceAll(l.Text, `\N`, "\n"))
	}
	return []byte(b.String())
}
