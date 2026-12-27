package mkvparser

import (
	"context"
	"testing"

	"seanime/internal/pgs"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// The header of a real old-style ASS track (an AnimeRG release's English track): its [Events]
// Format has five fields, so Matroska stores "ReadOrder,Layer,Style,Text".
const animeRGHeader = "[Script Info]\r\nScriptType: v4.00+\r\nPlayResX: 384\r\nPlayResY: 288\r\n\r\n[V4+ Styles]\r\n" +
	"Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, TertiaryColour, BackColour, Bold, Italic, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, AlphaLevel, Encoding\r\n" +
	"Style: Default,Arial,16,&Hffffff,&H00ffff,&H000000,&H000000,0,0,1,2,0,2,30,30,10,0,0\r\n\r\n" +
	"[Events]\r\nFormat: Layer, Start, End, Style, Text\r\n"

func subtitleOf(t *testing.T, track *TrackInfo, line string) *SubtitleEvent {
	t.Helper()
	logger := zerolog.Nop()
	mp := NewMetadataParser(nil, &logger)
	ch := make(chan *SubtitleEvent, 1)
	ev := mp.processSubtitleData(3, track, []byte(line), 1000, 2000, 0, &logger, map[uint8]*SubtitleEvent{}, ch,
		context.Background(), map[uint8]*pgs.PgsDecoder{}, 0)
	return ev
}

// Test-server run: every line of a track whose [Events] Format had fewer than the standard
// fields was dropped (len(values) < 9): the episode showed no subtitles at all.
func TestShortASSFormatKeepsEveryLine(t *testing.T) {
	track := &TrackInfo{CodecID: "S_TEXT/ASS", CodecPrivate: animeRGHeader}
	ev := subtitleOf(t, track, "11,0,Default,C-Call an ambulance!")
	require.NotNil(t, ev, "the line is kept")
	require.Equal(t, "C-Call an ambulance!", ev.Text)
	require.Equal(t, "Default", ev.ExtraData["style"])
	require.Equal(t, "0", ev.ExtraData["layer"])
	require.Equal(t, "11", ev.ExtraData["readorder"])

	ev = subtitleOf(t, track, "12,0,Default,Wait, what? No, no, no.\x00")
	require.Equal(t, "Wait, what? No, no, no.", ev.Text, "commas in the text kept, the trailing NUL gone")

	// The standard layout still parses as before.
	std := &TrackInfo{CodecID: "S_TEXT/ASS", CodecPrivate: "[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n"}
	ev = subtitleOf(t, std, "4,0,Top,Bob,0010,0020,0030,,Hello, world")
	require.Equal(t, "Hello, world", ev.Text)
	require.Equal(t, "Bob", ev.ExtraData["name"])
	require.Equal(t, "0010", ev.ExtraData["marginl"])
	require.Equal(t, "Top", ev.ExtraData["style"])

	// No header: the standard layout, and a shorter line still keeps its text.
	none := &TrackInfo{CodecID: "S_TEXT/ASS"}
	require.Equal(t, "Hi", subtitleOf(t, none, "4,0,Top,Bob,0,0,0,,Hi").Text)
	require.Equal(t, "C-Call an ambulance!", subtitleOf(t, none, "11,0,Default,C-Call an ambulance!").Text)

	// A text (SRT) line ending with a NUL loses it.
	srt := &TrackInfo{CodecID: "S_TEXT/UTF8"}
	require.NotContains(t, subtitleOf(t, srt, "Hello\x00").Text, "\x00")
}
