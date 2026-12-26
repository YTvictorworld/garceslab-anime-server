package timing

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// recap returns k lines of other text that last from `from` on, and where they end.
func recap(k int, from time.Duration) ([]Cue, time.Duration) {
	out := make([]Cue, k)
	t := from
	for i := range out {
		out[i] = Cue{Start: t + 500*ms, End: t + 2500*ms, Text: fmt.Sprintf("Previously, part %d!", i)}
		t += 3 * time.Second
	}
	return out, t
}

func TestNormText(t *testing.T) {
	if got := normText("  ¡Hola, MUNDO! 2º — ¿qué?"); got != "holamundo2ºqué" {
		t.Fatalf("got %q", got)
	}
}

func TestMatchText(t *testing.T) {
	a := track(150, 31, 0)

	// b: same text, +1.5 s, plus a 60 s recap inserted after line 80.
	withRecap := shifted(a, 1500*ms)
	block, _ := recap(20, withRecap[79].End)
	withRecap = slices.Concat(withRecap[:80], block, shifted(withRecap[80:], 60*time.Second))

	other := track(150, 32, 0) // different text ("seed 32")
	for i := range other {
		other[i].Text = fmt.Sprintf("otra frase número %d", i)
	}

	t.Run("same text +1.5 s", func(t *testing.T) {
		m := MatchText(a, shifted(a, 1500*ms))
		if m.Ratio != 1 || !m.Constant || m.Offset != 1500*ms || len(m.Pairs) != len(a) {
			t.Fatalf("%+v", m)
		}
		if len(m.Segments) != 1 || m.Segments[0] != (Segment{0, len(a) - 1, 1500 * ms}) {
			t.Fatalf("segments %+v", m.Segments)
		}
	})
	t.Run("recap inserted: two segments", func(t *testing.T) {
		m := MatchText(a, withRecap)
		t.Logf("ratio %.2f offset %v constant %v segments %+v", m.Ratio, m.Offset, m.Constant, m.Segments)
		if m.Ratio != 1 || m.Constant {
			t.Fatalf("ratio %v constant %v", m.Ratio, m.Constant)
		}
		want := []Segment{{0, 79, 1500 * ms}, {80, len(a) - 1, 61500 * ms}}
		if !slices.Equal(m.Segments, want) {
			t.Fatalf("segments %+v, want %+v", m.Segments, want)
		}
	})
	t.Run("different text", func(t *testing.T) {
		m := MatchText(a, other)
		if m.Ratio > 0.05 || len(m.Pairs) != 0 {
			t.Fatalf("ratio %v pairs %d", m.Ratio, len(m.Pairs))
		}
		if got := Shift(a, m); !slices.Equal(got, a) {
			t.Fatalf("Shift without pairs changed the cues")
		}
	})
	t.Run("one badly timed line does not make a segment", func(t *testing.T) {
		b := shifted(a, 1500*ms)
		b[40].Start += 3 * time.Second
		b[40].End += 3 * time.Second
		m := MatchText(a, b)
		if !m.Constant || len(m.Segments) != 1 || m.Offset != 1500*ms {
			t.Fatalf("%+v", m.Segments)
		}
	})
	t.Run("partial match keeps order", func(t *testing.T) {
		b := slices.Clone(a[:100])
		for i := 0; i < len(b); i += 2 {
			b[i].Text = "something else entirely"
		}
		m := MatchText(a, b)
		if m.Ratio < 0.3 || m.Ratio > 0.4 {
			t.Fatalf("ratio %v", m.Ratio)
		}
		for k := 1; k < len(m.Pairs); k++ {
			if m.Pairs[k][0] <= m.Pairs[k-1][0] || m.Pairs[k][1] <= m.Pairs[k-1][1] {
				t.Fatalf("pairs cross at %d: %v %v", k, m.Pairs[k-1], m.Pairs[k])
			}
		}
	})
	t.Run("empty", func(t *testing.T) {
		if m := MatchText(nil, a); m.Ratio != 0 || m.Segments != nil {
			t.Fatalf("%+v", m)
		}
	})
}

func TestShift(t *testing.T) {
	a := track(150, 31, 0)
	t.Run("constant", func(t *testing.T) {
		b := shifted(a, 1500*ms)
		if got := Shift(a, MatchText(a, b)); !slices.Equal(got, b) {
			t.Fatalf("constant shift does not land on b")
		}
	})
	t.Run("segments", func(t *testing.T) {
		b := shifted(a, 1500*ms)
		block, _ := recap(20, b[79].End)
		b = slices.Concat(b[:80], block, shifted(b[80:], 60*time.Second))
		got := Shift(a, MatchText(a, b))
		want := slices.Concat(b[:80], b[100:])
		if !slices.Equal(got, want) {
			t.Fatalf("segment shift does not land on b")
		}
	})
	t.Run("starts stay at or after zero", func(t *testing.T) {
		m := TextMatch{Pairs: [][2]int{{0, 0}}, Offset: -time.Hour, Constant: true}
		got := Shift([]Cue{{Start: time.Second, End: 3 * time.Second, Text: "x"}}, m)
		if got[0].Start != 0 || got[0].End != 2*time.Second {
			t.Fatalf("%+v", got[0])
		}
	})
}
