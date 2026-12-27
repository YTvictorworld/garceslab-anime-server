package assfmt

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The header of a real old-style track (an AnimeRG release's English track): its [Events] Format
// has five fields, so its stored lines are "ReadOrder,Layer,Style,Text".
const shortHeader = "[Script Info]\r\nScriptType: v4.00+\r\nPlayResX: 384\r\nPlayResY: 288\r\n\r\n[V4+ Styles]\r\n" +
	"Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, TertiaryColour, BackColour, Bold, Italic, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, AlphaLevel, Encoding\r\n" +
	"Style: Default,Arial,16,&Hffffff,&H00ffff,&H000000,&H000000,0,0,1,2,0,2,30,30,10,0,0\r\n\r\n" +
	"[Events]\r\nFormat: Layer, Start, End, Style, Text\r\n"

const standardHeader = "[Script Info]\nScriptType: v4.00+\n\n[V4+ Styles]\nFormat: Name, Fontname\nStyle: Default,Arial\n\n" +
	"[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n"

func TestEventFormat(t *testing.T) {
	require.Equal(t, []string{"layer", "start", "end", "style", "text"}, EventFormat(shortHeader))
	require.Equal(t, DefaultASSFormat(), EventFormat(standardHeader))
	require.Nil(t, EventFormat("[Script Info]\nTitle: x\n"))
	require.Nil(t, EventFormat(""))
	require.Equal(t, []string{"readorder", "layer", "style", "text"}, BlockFields(EventFormat(shortHeader)))
}

func TestSplitTrackLine(t *testing.T) {
	fields, text := SplitTrackLine("11,0,Default,C-Call an ambulance!", shortHeader, "S_TEXT/ASS")
	require.Equal(t, "C-Call an ambulance!", text)
	require.Equal(t, map[string]string{"readorder": "11", "layer": "0", "style": "Default"}, fields)

	_, text = SplitTrackLine("12,0,Default,Wait, what? No, no, no.", shortHeader, "S_TEXT/ASS")
	require.Equal(t, "Wait, what? No, no, no.", text, "commas in the text are kept")

	fields, text = SplitTrackLine("3,0,Main,Bob,0010,0020,0030,,Hello, world\x00", standardHeader, "S_TEXT/ASS")
	require.Equal(t, "Hello, world", text, "the trailing NUL goes")
	require.Equal(t, "Bob", fields["name"])
	require.Equal(t, "0010", fields["marginl"])
	require.Equal(t, "3", fields["readorder"])

	fields, text = SplitTrackLine("3,0,Main,Bob,0,0,0,,Hi", "", "S_TEXT/ASS")
	require.Equal(t, "Hi", text, "no header: the standard layout")
	require.Equal(t, "Main", fields["style"])

	_, text = SplitTrackLine("11,0,Default,C-Call an ambulance!", "", "S_TEXT/ASS")
	require.Equal(t, "C-Call an ambulance!", text, "no header and fewer fields: never dropped, the last field is the text")

	fields, text = SplitTrackLine("1,Marked=0,Default,Narrator,0,0,0,,Text, here", "", "S_TEXT/SSA")
	require.Equal(t, "Text, here", text)
	require.Equal(t, "Marked=0", fields["marked"])
}
