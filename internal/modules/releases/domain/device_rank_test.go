package domain

import (
	"slices"
	"testing"
)

func text(langs ...string) SubtitleTrack {
	return SubtitleTrack{Languages: langs, Text: true, Full: true}
}
func image(langs ...string) SubtitleTrack {
	return SubtitleTrack{Languages: langs, Image: true, Full: true}
}

// The subtitle order of plan §6, per device: the TV draws text (and ASS as text), a browser also
// draws image subtitles.
func TestSubtitleLevel(t *testing.T) {
	spa := []string{"es"}
	cases := []struct {
		name       string
		tracks     []SubtitleTrack
		drawsImage bool
		want       int
	}{
		{"Spanish text", []SubtitleTrack{text("es")}, false, SubtitlesPreferred},
		{"Spanish PGS on the TV: recognised first", []SubtitleTrack{image("es")}, false, SubtitlesImageToRecognise},
		{"Spanish PGS in a browser: drawn as it is", []SubtitleTrack{image("es")}, true, SubtitlesPreferred},
		{"English text: translated", []SubtitleTrack{text("en")}, false, SubtitlesTranslatable},
		{"French text: translated", []SubtitleTrack{text("fr")}, false, SubtitlesTranslatable},
		{"Portuguese text", []SubtitleTrack{text("pt")}, false, SubtitlesOtherText},
		{"English PGS on the TV", []SubtitleTrack{image("en")}, false, SubtitlesImageToRecognise},
		{"English PGS in a browser: still needs OCR to translate", []SubtitleTrack{image("en")}, true, SubtitlesImageToRecognise},
		{"Portuguese PGS: nothing usable", []SubtitleTrack{image("pt")}, false, SubtitlesNone},
		{"forced Spanish only", []SubtitleTrack{{Languages: []string{"es"}, Text: true}}, false, SubtitlesNone},
		{"no subtitles", nil, false, SubtitlesNone},
		{"the best track counts", []SubtitleTrack{image("en"), text("pt"), text("en"), text("es")}, false, SubtitlesPreferred},
		{"unknown kind counts as nothing", []SubtitleTrack{{Languages: []string{"es"}, Full: true}}, false, SubtitlesNone},
	}
	for _, c := range cases {
		if got := SubtitleLevel(c.tracks, spa, nil, c.drawsImage); got != c.want {
			t.Errorf("%s: level %d, want %d", c.name, got, c.want)
		}
	}
	if got := SubtitleLevel([]SubtitleTrack{text("de")}, spa, []string{"de"}, false); got != SubtitlesTranslatable {
		t.Errorf("a caller's translatable languages: level %d", got)
	}
}

// The ranking: the files that play here cheaply (direct, repackaged) are one group, ordered by
// subtitles; then unknown fit; then the ones that need conversion, by the same order. Direct
// before repackaged only as the last tie-break. Nothing is dropped.
func TestRankingOrder(t *testing.T) {
	type cand struct {
		name string
		r    Rank
	}
	r := func(f Fit, subs int) Rank { return Rank{Group: GroupOf(f), Subtitles: subs, Fit: f} }
	in := []cand{
		{"converted, Spanish", r(FitConverted, SubtitlesPreferred)},
		{"direct, no subtitles", r(FitDirect, SubtitlesNone)},
		{"repackaged, Spanish", r(FitRepackaged, SubtitlesPreferred)},
		{"unknown, Spanish", r(FitUnknown, SubtitlesPreferred)},
		{"direct, English", r(FitDirect, SubtitlesTranslatable)},
		{"direct, Spanish", r(FitDirect, SubtitlesPreferred)},
		{"converted, none", r(FitConverted, SubtitlesNone)},
	}
	slices.SortStableFunc(in, func(a, b cand) int {
		if c := CompareRank(a.r, b.r); c != 0 {
			return c
		}
		return CompareDirect(a.r, b.r)
	})
	var got []string
	for _, c := range in {
		got = append(got, c.name)
	}
	want := []string{
		"direct, Spanish", "repackaged, Spanish", // one group: repackaged Spanish beats direct English
		"direct, English", "direct, no subtitles",
		"unknown, Spanish",
		"converted, Spanish", "converted, none",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("order:\n got  %v\n want %v", got, want)
	}
	if CompareRank(r(FitDirect, SubtitlesPreferred), r(FitRepackaged, SubtitlesPreferred)) != 0 {
		t.Fatal("direct and repackaged are one group: only the last tie-break tells them apart")
	}
}
