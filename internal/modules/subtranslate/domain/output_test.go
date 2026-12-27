package domain

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"seanime/internal/modules/subtranslate/domain/markers"

	"github.com/stretchr/testify/require"
)

func TestBreakLine(t *testing.T) {
	short := "¿Dónde estabas?"
	if BreakLine(short) != short {
		t.Fatal("a short line is kept")
	}
	kept := "Ya te dije⟦N⟧que esperaras aquí conmigo un buen rato, ¿sí?"
	if BreakLine(kept) != kept {
		t.Fatal("the model's break is kept")
	}
	long := "Te dije que me esperaras en la estación, pero nunca llegaste a tiempo."
	got := BreakLine(long)
	rows := strings.Split(got, markers.Break)
	if len(rows) != 2 {
		t.Fatalf("one break: %q", got)
	}
	for _, r := range rows {
		if utf8.RuneCountInString(r) > MaxRowChars {
			t.Fatalf("row too long: %q", r)
		}
	}
	if !strings.HasSuffix(rows[0], "estación,") {
		t.Fatalf("prefers the comma near the middle: %q", got)
	}
	tagged := "Te dije que ⟦1⟧me esperaras⟦2⟧ en la estación de siempre, pero no viniste."
	if got := BreakLine(tagged); strings.Count(got, markers.Break) != 1 || strings.Contains(got, "⟦1⟦") {
		t.Fatalf("placeholders are not split: %q", got)
	}
	noShort := "Quiero que vengas mañana a la casa de mi abuela y que traigas el pastel"
	for _, r := range strings.Split(BreakLine(noShort), markers.Break)[:1] {
		w := strings.Fields(r)
		if l := w[len(w)-1]; utf8.RuneCountInString(l) <= 2 {
			t.Fatalf("a short word is left at the end of the first row: %q", r)
		}
	}
}

func TestMayBreak(t *testing.T) {
	if !MayBreak(CodecASS, Line{Style: "Default", Text: "Hello there"}) {
		t.Fatal("dialogue may break")
	}
	if MayBreak(CodecASS, Line{Style: "Default", Text: `{\an8}Hello there`}) {
		t.Fatal("explicit alignment keeps its layout")
	}
	if !MayBreak(CodecSRT, Line{Text: "x"}) {
		t.Fatal("SRT may break")
	}
}

func TestGapLine(t *testing.T) {
	if got := GapLine(CodecASS, `{\an8\pos(10,10)}Hello`); got != `{\an8\pos(10,10)}{\i1\alpha&H50&}Hello` {
		t.Fatalf("position first, then the gap style: %q", got)
	}
	if got := GapLine(CodecSRT, "Hello"); got != "<i>Hello</i>" {
		t.Fatalf("%q", got)
	}
}

func TestTranslatedHeaderAndBuild(t *testing.T) {
	h := "[Script Info]\r\nTitle: Episode 1\r\nPlayResX: 1920\r\nYCbCr Matrix: TV.709\r\n\r\n[V4+ Styles]\r\nStyle: Default,Arial,64\r\n"
	out := TranslatedHeader(h, HeaderInfo{Model: "qwen", SourceName: "inglés", Date: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)})
	for _, want := range []string{"Title: Episode 1 (traducción automática)", "; Traducción automática (qwen, 2026-12-21) desde inglés", "PlayResX: 1920", "YCbCr Matrix: TV.709", "\r\n"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %q", want, out)
		}
	}
	untitled := TranslatedHeader("", HeaderInfo{Model: "m"})
	if !strings.Contains(untitled, "Title: (traducción automática)") || !strings.Contains(untitled, "[V4+ Styles]") {
		t.Fatalf("%q", untitled)
	}
	file := string(BuildASS(out, []Line{
		{ReadOrder: 1, Start: 2 * time.Second, End: 3 * time.Second, Style: "Default", Text: "B, con coma"},
		{ReadOrder: 0, Start: time.Second, End: 2*time.Second + 500*time.Millisecond, Name: "Riko", Text: "A\nsalto"},
	}))
	if !strings.Contains(file, "Format: Layer, Start, End") || !strings.Contains(file, "Dialogue: 0,0:00:01.00,0:00:02.50,Default,Riko,0,0,0,,A\\Nsalto\n") {
		t.Fatalf("%s", file)
	}
	if strings.Index(file, "A\\Nsalto") > strings.Index(file, "B, con coma") {
		t.Fatal("read order")
	}
	srt := string(BuildSRT([]Line{{Start: 3723500 * time.Millisecond, End: 3724 * time.Second, Text: `uno\Ndos`}}))
	if srt != "1\n01:02:03,500 --> 01:02:04,000\nuno\ndos\n\n" {
		t.Fatalf("%q", srt)
	}
}

// Test-server run: a source track whose [Events] Format has five fields kept that line in the
// translated file, under Dialogue lines with the standard ten: players read the fields as text.
func TestBuildASSWritesTheStandardEventsFormat(t *testing.T) {
	header := "[Script Info]\r\nScriptType: v4.00+\r\n\r\n[V4+ Styles]\r\nFormat: Name, Fontname\r\nStyle: Default,Arial\r\n\r\n" +
		"[Events]\r\nFormat: Layer, Start, End, Style, Text\r\n"
	file := string(BuildASS(header, []Line{{ReadOrder: 1, Start: time.Second, End: 2 * time.Second, Style: "Default", Text: "¡Llamen a una ambulancia!"}}))
	require.Contains(t, file, "[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	require.NotContains(t, file, "Format: Layer, Start, End, Style, Text\n")
	require.Contains(t, file, "Dialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,¡Llamen a una ambulancia!")
	require.Contains(t, file, "Format: Name, Fontname", "the styles' Format is kept")

	noFormat := string(BuildASS("[Script Info]\n\n[Events]\n", nil))
	require.Contains(t, noFormat, "[Events]\nFormat: Layer, Start, End, Style, Name")
}
