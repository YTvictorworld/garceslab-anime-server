// Package domain holds the rules of automatic subtitle translation (Garceslab Anime): which
// track to translate and whether to translate at all, how a source line becomes a line for
// the model and back, the order in which chunks are translated while someone watches, job
// priorities, retention, the airing-episode queue and subtitle timing correction. No I/O.
package domain

import (
	"strings"
	"time"
	"unicode"

	"seanime/internal/modules/subtranslate/domain/ass"
	"seanime/internal/modules/subtranslate/domain/markers"
	"seanime/internal/modules/subtranslate/domain/srt"
)

// Codec IDs of the Matroska text subtitle tracks that can be translated.
const (
	CodecASS    = "S_TEXT/ASS"
	CodecSSA    = "S_TEXT/SSA"
	CodecSRT    = "S_TEXT/UTF8"
	CodecWebVTT = "S_TEXT/WEBVTT"
)

// IsTextCodec reports whether a track codec carries text that can be translated (image
// subtitles, PGS and VobSub, would need OCR and are out of scope).
func IsTextCodec(codec string) bool {
	switch strings.ToUpper(codec) {
	case CodecASS, CodecSSA, CodecSRT, CodecWebVTT:
		return true
	}
	return false
}

// IsASSCodec reports whether a codec is ASS or SSA (styles and override tags).
func IsASSCodec(codec string) bool {
	c := strings.ToUpper(codec)
	return c == CodecASS || c == CodecSSA
}

// Line is one subtitle event of a track, as the Matroska block carries it: an ASS block
// is "ReadOrder, Layer, Style, Name, MarginL, MarginR, MarginV, Effect, Text" with the
// times from the block; an SRT/WebVTT block is only the text. The same shape goes to the
// clients (the TV's streamed subtitle lines), so a translated line is the source line with
// another Text: times, order, style and position never change.
type Line struct {
	ReadOrder int
	Start     time.Duration
	End       time.Duration
	Layer     int
	Style     string
	Name      string
	MarginL   int
	MarginR   int
	MarginV   int
	Effect    string
	Text      string
}

// Duration is how long the line is on screen.
func (l Line) Duration() time.Duration { return l.End - l.Start }

// Kind is what a line is, for deciding whether to translate it.
type Kind = ass.Kind

// The kinds of line (see ass.Kind).
const (
	KindDialogue = ass.KindDialogue
	KindSign     = ass.KindSign
	KindSong     = ass.KindSong
	KindDrawing  = ass.KindDrawing
	KindKaraoke  = ass.KindKaraoke
	KindEffect   = ass.KindEffect
	KindComment  = ass.KindComment
	KindNoLetter = ass.KindNoLetter
)

// SignsMode says which on-screen signs are translated: none, the simple ones (the default:
// one short text without per-glyph animation) or all.
type SignsMode string

// The signs modes.
const (
	SignsNone   SignsMode = "none"
	SignsSimple SignsMode = "simple"
	SignsAll    SignsMode = "all"
)

// Classify says what a line is. ASS lines use the style, the name and the override tags;
// SRT/WebVTT lines are dialogue unless they have no letters.
func Classify(codec string, l Line) Kind {
	if IsASSCodec(codec) {
		ev := ass.Event{Type: "Dialogue", Layer: l.Layer, Style: l.Style, Name: l.Name, Effect: l.Effect, Text: l.Text}
		return ev.Classify()
	}
	if !hasLetter(markers.Plain(srt.Mask(l.Text).Text)) {
		return KindNoLetter
	}
	return KindDialogue
}

// Translatable reports whether a line goes to the model: dialogue always; signs by mode
// (simple: one short text without per-glyph animation); songs (OP/ED and karaoke), drawings,
// effects and lines without letters never (the owner's answer: openings and endings are
// copied as they are).
func Translatable(codec string, l Line, signs SignsMode) bool {
	switch Classify(codec, l) {
	case KindDialogue:
		return true
	case KindSign:
		switch signs {
		case SignsAll:
			return true
		case SignsNone:
			return false
		}
		ev := ass.Event{Type: "Dialogue", Style: l.Style, Text: l.Text}
		return ev.SimpleSign()
	}
	return false
}

// Mask turns a line's text into the line for the model (placeholders for the tags).
func Mask(codec string, text string) markers.Masked {
	if IsASSCodec(codec) {
		return ass.Mask(text)
	}
	return srt.Mask(text)
}

// PlainText is the visible text of a line (no tags; breaks become spaces).
func PlainText(codec string, text string) string {
	return markers.Plain(Mask(codec, text).Text)
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}
