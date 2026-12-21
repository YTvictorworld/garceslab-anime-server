package domain

import "testing"

func tr(n int, codec, lang, name string) Track {
	return Track{Number: n, Codec: codec, Languages: []string{lang}, Name: name}
}

func TestDecide(t *testing.T) {
	pgs := "S_HDMV/PGS"
	cases := []struct {
		name   string
		tracks []Track
		state  DecisionState
		source int
	}{
		{"complete es-419 means nothing to do", []Track{tr(3, CodecASS, "en", ""), tr(4, CodecASS, "es", "Español (Latinoamérica)")}, DecisionHasTarget, 0},
		{"forced Spanish is translated", []Track{{Number: 3, Codec: CodecASS, Languages: []string{"es"}, Forced: true}, tr(4, CodecASS, "en", "")}, DecisionTranslate, 4},
		{"Spanish (Signs) is translated", []Track{tr(3, CodecASS, "es", "Spanish (Signs)"), tr(4, CodecSRT, "en", "")}, DecisionTranslate, 4},
		{"Spanish image track counts as Spanish", []Track{tr(3, pgs, "es", ""), tr(4, CodecASS, "en", "")}, DecisionHasTarget, 0},
		{"only PGS", []Track{tr(3, pgs, "en", "")}, DecisionNoSource, 0},
		{"nothing", nil, DecisionNoSource, 0},
		{"English before French", []Track{tr(3, CodecASS, "fr", ""), tr(4, CodecASS, "en", "")}, DecisionTranslate, 4},
		{"English Signs & Songs loses to full French", []Track{tr(3, CodecASS, "en", "Signs & Songs"), tr(4, CodecASS, "fr", "")}, DecisionTranslate, 4},
		{"ASS before SRT", []Track{tr(3, CodecSRT, "en", ""), tr(4, CodecASS, "en", "")}, DecisionTranslate, 4},
		{"SDH loses to plain", []Track{tr(3, CodecSRT, "en", "English SDH"), tr(4, CodecSRT, "en", "English")}, DecisionTranslate, 4},
		{"Full wins", []Track{tr(3, CodecASS, "en", "English"), tr(4, CodecASS, "en", "Full Subtitles")}, DecisionTranslate, 4},
		{"other language before Japanese", []Track{tr(3, CodecASS, "ja", ""), tr(4, CodecASS, "ko", "")}, DecisionTranslate, 4},
		{"Japanese as a last resort", []Track{tr(3, CodecASS, "ja", ""), tr(4, pgs, "en", "")}, DecisionTranslate, 3},
		{"default track breaks the tie", []Track{tr(3, CodecASS, "en", ""), {Number: 4, Codec: CodecASS, Languages: []string{"en"}, Default: true}}, DecisionTranslate, 4},
		{"file order last", []Track{tr(5, CodecASS, "en", ""), tr(4, CodecASS, "en", "")}, DecisionTranslate, 5},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := Decide(c.tracks, DecideOptions{})
			if d.State != c.state {
				t.Fatalf("state %s, want %s", d.State, c.state)
			}
			if c.state == DecisionTranslate && d.Source.Number != c.source {
				t.Fatalf("source track %d, want %d", d.Source.Number, c.source)
			}
		})
	}
}

func TestDecideIgnoredLabelsFromProfile(t *testing.T) {
	tracks := []Track{tr(3, CodecASS, "es", "Español (Carteles)"), tr(4, CodecASS, "en", "")}
	if d := Decide(tracks, DecideOptions{}); d.State != DecisionHasTarget {
		t.Fatalf("with the default labels a 'Carteles' track is complete Spanish: %s", d.State)
	}
	if d := Decide(tracks, DecideOptions{IgnoredLabels: []string{"carteles"}}); d.State != DecisionTranslate || d.Source.Number != 4 {
		t.Fatalf("with the profile's label it is not: %+v", d)
	}
}

func TestSuspiciousSource(t *testing.T) {
	if !SuspiciousSource(20, 300, 24) {
		t.Error("20 lines against 300 is a signs track")
	}
	if !SuspiciousSource(30, 0, 24) {
		t.Error("30 dialogue lines in 24 minutes is a signs track")
	}
	if SuspiciousSource(30, 0, 5) {
		t.Error("a 5-minute short can have 30 lines")
	}
	if SuspiciousSource(320, 300, 24) {
		t.Error("a full track is fine")
	}
}
