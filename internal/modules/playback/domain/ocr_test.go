package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOCRTrackIDs(t *testing.T) {
	require.Equal(t, "ocr-3", OCRTrackID(3))
	for in, want := range map[string]int64{"ocr-3": 3, "ocr-3.srt": 3, "ocr-12": 12} {
		got, ok := ParseOCRTrackID(in)
		require.True(t, ok, in)
		require.Equal(t, want, got, in)
	}
	for _, bad := range []string{"", "ocr-", "ocr-0", "ocr--1", "ocr-x", "3", "ocr-1234567", "../ocr-3", "ocr-3.ass"} {
		_, ok := ParseOCRTrackID(bad)
		require.False(t, ok, bad)
	}
}

func TestOCRFileKey(t *testing.T) {
	a := OCRFile{Provider: "torbox", InfoHash: "ABC", FileID: "1"}
	require.Equal(t, a.Key(), OCRFile{Provider: "TorBox", InfoHash: "abc", FileID: "1"}.Key(), "case doesn't matter")
	require.NotEqual(t, a.Key(), OCRFile{Provider: "torbox", InfoHash: "abc", FileID: "2"}.Key())
	require.Len(t, a.Key(), 24)
	require.True(t, a.Valid())
	require.False(t, OCRFile{Provider: "torbox"}.Valid())
}

// The image's language data: English, French and Spanish (plan §5.2); nothing else is recognised.
func TestOCRLanguages(t *testing.T) {
	for tag, want := range map[string]string{"eng": "eng", "en": "eng", "en-US": "eng", "fre": "fra", "fra": "fra", "fr-CA": "fra", "spa": "spa", "es-419": "spa"} {
		got, ok := OCRLanguage(tag)
		require.True(t, ok, tag)
		require.Equal(t, want, got, tag)
	}
	for _, tag := range []string{"jpn", "ja", "por", "", "und"} {
		_, ok := OCRLanguage(tag)
		require.False(t, ok, tag)
	}
	require.Equal(t, "English (OCR, automatic)", OCRTrackName("eng"))
	require.Equal(t, "fre", OCRTrackLanguage("fra"))
}

// Signs are skipped (plan §5.5): several objects at once, the upper half of the screen, an
// unusual colour.
func TestSignLike(t *testing.T) {
	dialogue := ImageSubtitleEvent{Objects: 1, X: 300, Y: 600, Width: 680, Height: 80, CanvasWidth: 1280, CanvasHeight: 720}
	require.False(t, SignLike(dialogue))
	two := dialogue
	two.Objects = 2
	require.True(t, SignLike(two))
	top := dialogue
	top.Y = 40
	require.True(t, SignLike(top))
	red := dialogue
	red.UnusualColour = true
	require.True(t, SignLike(red))

	require.True(t, UsualSubtitleColour(255, 255, 255), "white")
	require.True(t, UsualSubtitleColour(200, 200, 205), "light grey")
	require.True(t, UsualSubtitleColour(250, 230, 40), "yellow")
	require.False(t, UsualSubtitleColour(230, 30, 30), "red")
	require.False(t, UsualSubtitleColour(60, 200, 255), "cyan")
	require.False(t, UsualSubtitleColour(40, 40, 40), "dark")
}

// Tesseract's TSV: words grouped by line, with their mean confidence; lines under 60 dropped.
func TestTesseractTSV(t *testing.T) {
	tsv := "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
		"1\t1\t0\t0\t0\t0\t0\t0\t100\t50\t-1\t\n" +
		"5\t1\t1\t1\t1\t1\t1\t1\t1\t1\t96.5\tThe\n" +
		"5\t1\t1\t1\t1\t2\t1\t1\t1\t1\t93.5\tquick\n" +
		"5\t1\t1\t1\t2\t1\t1\t1\t1\t1\t30\t~#*\n" +
		"5\t1\t1\t1\t2\t2\t1\t1\t1\t1\t20\t;;\n" +
		"5\t1\t1\t1\t3\t1\t1\t1\t1\t1\t90\t\n"
	lines := ParseTesseractTSV(tsv)
	require.Equal(t, []OCRLine{{Text: "The quick", Confidence: 95}, {Text: "~#* ;;", Confidence: 25}}, lines)
	text, dropped := KeepOCRLines(lines)
	require.Equal(t, "The quick", text)
	require.Equal(t, 1, dropped)
	require.Empty(t, ParseTesseractTSV(""))
	require.Empty(t, ParseTesseractTSV("garbage\nmore garbage"))
}

func TestFormatSRT(t *testing.T) {
	srt := FormatSRT([]OCRCue{
		{Start: 500 * time.Millisecond, End: 2500 * time.Millisecond, Text: "The quick brown fox"},
		{Start: 3 * time.Second, End: 3 * time.Second, Text: "zero length: skipped"},
		{Start: 3 * time.Second, End: 4 * time.Second, Text: " "},
		{Start: time.Hour + 2*time.Minute + 3*time.Second + 45*time.Millisecond, End: time.Hour + 2*time.Minute + 5*time.Second, Text: "Up there", Top: true},
	})
	require.Equal(t, "1\n00:00:00,500 --> 00:00:02,500\nThe quick brown fox\n\n"+
		"2\n01:02:03,045 --> 01:02:05,000\n{\\an8}Up there\n\n", srt)
}

// OCR is called for when the subtitles a person wants are only images (plan §5.3 step 1).
func TestNeedsOCR(t *testing.T) {
	pref, trans := []string{"spa"}, []string{"eng", "fre"}
	pgs := func(track int64, lang string) SubtitleStream {
		return SubtitleStream{Track: track, Kind: SubtitleImage, Language: lang}
	}
	text := func(track int64, lang string) SubtitleStream {
		return SubtitleStream{Track: track, Kind: SubtitleText, Language: lang}
	}
	s, ok := NeedsOCR([]SubtitleStream{pgs(3, "eng")}, pref, trans)
	require.True(t, ok)
	require.EqualValues(t, 3, s.Track)

	s, ok = NeedsOCR([]SubtitleStream{pgs(3, "eng"), pgs(4, "spa")}, pref, trans)
	require.True(t, ok)
	require.EqualValues(t, 4, s.Track, "the preferred language first")

	_, ok = NeedsOCR([]SubtitleStream{pgs(3, "eng"), text(4, "eng")}, pref, trans)
	require.False(t, ok, "an English text track: translation uses it")
	_, ok = NeedsOCR([]SubtitleStream{pgs(3, "jpn")}, pref, trans)
	require.False(t, ok, "no OCR language data for Japanese")
	_, ok = NeedsOCR([]SubtitleStream{pgs(3, "por")}, pref, trans)
	require.False(t, ok, "neither preferred nor translatable")
	forced := pgs(3, "eng")
	forced.Forced = true
	_, ok = NeedsOCR([]SubtitleStream{forced}, pref, trans)
	require.False(t, ok, "forced (signs) tracks aren't recognised")

	// The profile's languages are canonical keys ("es"), the file's ISO 639-2 ("spa").
	s, ok = NeedsOCR([]SubtitleStream{pgs(3, "eng"), pgs(4, "spa")}, []string{"es"}, DefaultOCRTranslatable())
	require.True(t, ok)
	require.EqualValues(t, 4, s.Track)
	_, ok = NeedsOCR([]SubtitleStream{pgs(3, "eng"), text(4, "en")}, []string{"es"}, DefaultOCRTranslatable())
	require.False(t, ok)
}

// Review MEDIUM 1: an OCR track's text has a cap of lines and bytes, and cues are put in time
// order once.
func TestOCRTrackCaps(t *testing.T) {
	var cues []OCRCue
	for i := 0; i < OCRMaxCues+50; i++ {
		cues = append(cues, OCRCue{Start: time.Duration(OCRMaxCues+50-i) * time.Second, End: time.Duration(OCRMaxCues+51-i) * time.Second, Text: "a line"})
	}
	sorted := SortOCRCues(cues)
	require.Equal(t, time.Second, sorted[0].Start)
	require.Equal(t, time.Duration(OCRMaxCues+50)*time.Second, cues[0].Start, "the input is left as it was")
	require.Equal(t, OCRMaxCues, strings.Count(FormatSRT(sorted), " --> "))

	long := strings.Repeat("x", 1<<20)
	srt := FormatSRT([]OCRCue{{Start: 0, End: time.Second, Text: long}, {Start: time.Second, End: 2 * time.Second, Text: long},
		{Start: 2 * time.Second, End: 3 * time.Second, Text: long}})
	require.LessOrEqual(t, len(srt), OCRMaxSRTBytes)
	require.Equal(t, 1, strings.Count(srt, " --> "))
}

// Review LOW 7: recognised text can't make fake cues: blank lines inside a cue are collapsed and
// "-->" is neutralised.
func TestOCRTextStaysInItsCue(t *testing.T) {
	srt := FormatSRT([]OCRCue{
		{Start: time.Second, End: 2 * time.Second, Text: "Hello\n\n\n2\n00:00:09,000 --> 00:00:10,000\nfake"},
		{Start: 3 * time.Second, End: 4 * time.Second, Text: " \n\r\n"},
	})
	require.Equal(t, "1\n00:00:01,000 --> 00:00:02,000\nHello\n2\n00:00:09,000 -> 00:00:10,000\nfake\n\n", srt)
}

// Review LOW 5: track numbers the demuxer can't select (over 64) are never picked (and never
// narrowed to another track's number).
func TestOCRTrackNumbersOver64AreRefused(t *testing.T) {
	require.True(t, OCRTrackSupported(64))
	require.False(t, OCRTrackSupported(65))
	require.False(t, OCRTrackSupported(257))
	require.False(t, OCRTrackSupported(0))
	_, ok := NeedsOCR([]SubtitleStream{{Track: 65, Kind: SubtitleImage, Language: "eng"}}, []string{"en"}, DefaultOCRTranslatable())
	require.False(t, ok)
}
