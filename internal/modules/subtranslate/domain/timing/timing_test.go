package timing

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// rng is a small deterministic generator (an LCG) for synthetic tracks.
type rng struct{ s uint64 }

func (r *rng) next() uint64 {
	r.s = r.s*6364136223846793005 + 1442695040888963407
	return r.s >> 33
}

// between returns a duration in [lo, hi].
func (r *rng) between(lo, hi time.Duration) time.Duration {
	return lo + time.Duration(r.next()%uint64(hi-lo+1))
}

// pct reports true with probability p/100.
func (r *rng) pct(p int) bool { return int(r.next()%100) < p }

const ms = time.Millisecond

// track builds n chronological dialogue lines: gaps 0.3–2 s, durations 1–4 s.
func track(n int, seed uint64, from time.Duration) []Cue {
	r := &rng{seed}
	out := make([]Cue, n)
	t := from
	for i := range out {
		t += r.between(300*ms, 2000*ms)
		d := r.between(1000*ms, 4000*ms)
		out[i] = Cue{Start: t, End: t + d, Text: fmt.Sprintf("line %d of seed %d", i, seed)}
		t += d
	}
	return out
}

func shifted(c []Cue, d time.Duration) []Cue {
	out := slices.Clone(c)
	for i := range out {
		out[i].Start += d
		out[i].End += d
	}
	return out
}

// jitter makes p % of the lines early by 0.6–2.6 s (the Bleach case).
func jitter(c []Cue, seed uint64, p int) []Cue {
	r := &rng{seed}
	out := slices.Clone(c)
	for i := range out {
		if r.pct(p) {
			d := r.between(600*ms, 2600*ms)
			out[i].Start -= d
			out[i].End -= d
		}
	}
	return out
}

// checkInvariants: same count and text, no shift beyond limit (except a negative start
// clamped to zero), no new inversion.
func checkInvariants(t *testing.T, in, out []Cue, limit time.Duration) {
	t.Helper()
	if len(in) != len(out) {
		t.Fatalf("count %d -> %d", len(in), len(out))
	}
	for i := range in {
		if in[i].Text != out[i].Text {
			t.Fatalf("line %d text changed: %q -> %q", i, in[i].Text, out[i].Text)
		}
		if d := abs(out[i].Start - in[i].Start); d > limit && (in[i].Start >= 0 || out[i].Start != 0) {
			t.Fatalf("line %d shifted %v > %v", i, d, limit)
		}
		if out[i].End < out[i].Start {
			t.Fatalf("line %d ends before it starts: %v %v", i, out[i].Start, out[i].End)
		}
		if i > 0 && in[i].Start >= in[i-1].Start && out[i].Start < out[i-1].Start {
			t.Fatalf("line %d now starts before line %d: %v < %v", i, i-1, out[i].Start, out[i-1].Start)
		}
	}
}

func TestAlign(t *testing.T) {
	ref := track(300, 1, 10*time.Second)

	split := shifted(ref, 1200*ms) // line 100 split in two halves, whole track +1.2 s
	{
		c := split[100]
		mid := (c.Start + c.End) / 2
		a, b := c, c
		a.End, b.Start = mid, mid
		split = slices.Concat(split[:100], []Cue{a, b}, split[101:])
	}
	refSplit := slices.Clone(ref) // reference has line 150 split in two
	{
		c := refSplit[150]
		mid := (c.Start + c.End) / 2
		a, b := c, c
		a.End, b.Start = mid, mid
		refSplit = slices.Concat(refSplit[:150], []Cue{a, b}, refSplit[151:])
	}
	small := track(300, 7, 0)
	for i := range small {
		small[i].Start += time.Duration(int64(i%5)-2) * 20 * ms // ±40 ms of noise
	}

	tests := []struct {
		name       string
		target     []Cue
		ref        []Cue
		mode       Mode
		minWithin  float64 // WithinPctAfter at least
		maxOutside float64 // AfterOutsidePct at most
		unchanged  bool
	}{
		{name: "already correct", target: slices.Clone(ref), ref: ref, mode: ModeOK, minWithin: 100, unchanged: true},
		{name: "small noise is ok", target: small, ref: track(300, 7, 0), mode: ModeOK, minWithin: 100, unchanged: true},
		{name: "constant +1.5 s", target: shifted(ref, 1500*ms), ref: ref, mode: ModeConstant, minWithin: 99},
		{name: "constant -2.2 s", target: shifted(ref, -2200*ms), ref: ref, mode: ModeConstant, minWithin: 99},
		{name: "bleach: 37 % early 0.6-2.6 s", target: jitter(ref, 42, 37), ref: ref, mode: ModePiecewise, minWithin: 95, maxOutside: 5},
		{name: "bleach plus constant +0.8 s", target: shifted(jitter(ref, 43, 37), 800*ms), ref: ref, mode: ModePiecewise, minWithin: 95, maxOutside: 5},
		{name: "target line split in two", target: split, ref: ref, mode: ModeConstant, minWithin: 99},
		{name: "reference line split in two", target: shifted(ref, -900*ms), ref: refSplit, mode: ModeConstant, minWithin: 99},
		{name: "too few cues", target: shifted(ref[:12], time.Second), ref: ref[:12], mode: ModeNone, unchanged: true},
		{name: "empty reference", target: ref, ref: nil, mode: ModeNone, unchanged: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, rep := Align(tt.target, tt.ref, Options{})
			t.Logf("%+v", rep)
			checkInvariants(t, tt.target, out, defaultMaxShift)
			if rep.Mode != tt.mode {
				t.Fatalf("mode %q, want %q", rep.Mode, tt.mode)
			}
			if rep.Total != len(tt.target) {
				t.Errorf("total %d, want %d", rep.Total, len(tt.target))
			}
			if tt.unchanged {
				if !slices.Equal(out, tt.target) || rep.Corrected != 0 {
					t.Fatalf("track changed (%d lines)", rep.Corrected)
				}
				return
			}
			if rep.WithinPctAfter < tt.minWithin {
				t.Errorf("within after %.1f %%, want >= %.1f", rep.WithinPctAfter, tt.minWithin)
			}
			if rep.AfterOutsidePct > tt.maxOutside {
				t.Errorf("outside after %.1f %%, want <= %.1f", rep.AfterOutsidePct, tt.maxOutside)
			}
			if got := Measure(tt.target, tt.ref, Options{}); got != rep {
				t.Errorf("Measure %+v differs from Align's report", got)
			}
		})
	}
}

func TestAlignConstantShiftsEveryLine(t *testing.T) {
	ref := track(200, 3, 5*time.Second)
	out, rep := Align(shifted(ref, 1500*ms), ref, Options{})
	if rep.Mode != ModeConstant || rep.Median != 1500*ms || rep.Spread != 0 || rep.OutsidePct != 100 {
		t.Fatalf("report %+v", rep)
	}
	if !slices.Equal(out, ref) || rep.Corrected != len(ref) {
		t.Fatalf("not restored exactly (%d corrected)", rep.Corrected)
	}
}

// noisy shifts every line by d plus independent noise of up to ±n on start and end.
func noisy(c []Cue, seed uint64, d, n time.Duration) []Cue {
	r := &rng{seed}
	out := slices.Clone(c)
	for i := range out {
		out[i].Start += d + r.between(-n, n)
		out[i].End += d + r.between(-n, n)
	}
	return out
}

func TestAlignNoisyConstant(t *testing.T) {
	ref := track(300, 13, 20*time.Second)
	for _, n := range []time.Duration{100 * ms, 200 * ms, 300 * ms} {
		t.Run(n.String(), func(t *testing.T) {
			target := noisy(ref, 14, 1500*ms, n)
			out, rep := Align(target, ref, Options{})
			t.Logf("%+v", rep)
			checkInvariants(t, target, out, defaultMaxShift)
			if rep.Matched < 270 || abs(rep.Median-1500*ms) > 50*ms {
				t.Fatalf("report %+v", rep)
			}
			if rep.Mode != ModeConstant && rep.Mode != ModePiecewise {
				t.Fatalf("mode %q", rep.Mode)
			}
			if rep.WithinPctAfter < 90 || rep.AfterOutsidePct > 1 {
				t.Fatalf("report %+v", rep)
			}
		})
	}
}

func TestAlignBleach(t *testing.T) {
	ref := track(400, 11, 30*time.Second)
	target := jitter(ref, 99, 37)
	out, rep := Align(target, ref, Options{})
	t.Logf("%+v", rep)
	checkInvariants(t, target, out, defaultMaxShift)
	if rep.Mode != ModePiecewise || rep.OutsidePct < 25 || rep.AfterOutsidePct >= 5 {
		t.Fatalf("report %+v", rep)
	}
	if !slices.IsSortedFunc(out, func(a, b Cue) int { return int(a.Start - b.Start) }) {
		t.Fatalf("corrected track is not in order")
	}
	// The lines that were right stay where they were.
	for i := range ref {
		if target[i] == ref[i] && out[i].Start != ref[i].Start {
			t.Errorf("good line %d moved %v -> %v", i, ref[i].Start, out[i].Start)
		}
	}
}

func TestAlignEndsDoNotOverlapNext(t *testing.T) {
	ref := track(200, 5, 0)
	target := jitter(ref, 6, 37)
	out, _ := Align(target, ref, Options{})
	for i := 0; i+1 < len(out); i++ {
		if target[i].End <= target[i+1].Start && out[i].End > out[i+1].Start {
			t.Fatalf("line %d now overlaps the next: end %v > start %v", i, out[i].End, out[i+1].Start)
		}
	}
}

// sceneCut: the reference has 20 extra lines in the middle (in a gap of the target)
// and after them the target is late by jump.
func sceneCut(jump time.Duration) (target, ref []Cue, cut int) {
	first := track(120, 21, 10*time.Second)
	extra := track(20, 22, first[len(first)-1].End)
	second := track(120, 23, extra[len(extra)-1].End)
	ref = slices.Concat(first, extra, second)
	target = slices.Concat(slices.Clone(first), shifted(second, jump))
	return target, ref, len(first)
}

func TestAlignSceneCut(t *testing.T) {
	t.Run("jump within MaxShift is corrected", func(t *testing.T) {
		target, ref, _ := sceneCut(2500 * ms)
		out, rep := Align(target, ref, Options{})
		t.Logf("%+v", rep)
		checkInvariants(t, target, out, defaultMaxShift)
		if rep.Mode != ModePiecewise || rep.WithinPctAfter < 95 || rep.Matched < len(target)-5 {
			t.Fatalf("report %+v", rep)
		}
		want := slices.Concat(ref[:120], ref[140:])
		for i := range out {
			if abs(out[i].Start-want[i].Start) > withinLimit {
				t.Errorf("line %d at %v, want %v", i, out[i].Start, want[i].Start)
			}
		}
	})
	t.Run("jump beyond MaxShift is reported, not forced", func(t *testing.T) {
		target, ref, cut := sceneCut(4 * time.Second)
		out, rep := Align(target, ref, Options{})
		t.Logf("%+v", rep)
		checkInvariants(t, target, out, defaultMaxShift)
		for i := range cut {
			if abs(out[i].Start-ref[i].Start) > withinLimit {
				t.Errorf("line %d before the cut at %v, want %v", i, out[i].Start, ref[i].Start)
			}
		}
		// Lines after the cut can't reach their place within 3 s: they must not be
		// paired with their neighbours (which would report them as fixed) but show
		// up as unmatched.
		if unmatched := rep.Total - rep.Matched; unmatched < (len(out)-cut)*3/4 {
			t.Fatalf("report %+v: only %d unmatched of %d unfixable lines", rep, unmatched, len(out)-cut)
		}
		moved := 0
		for i := cut; i < len(out); i++ {
			if out[i] != target[i] {
				moved++
			}
		}
		if moved > (len(out)-cut)/4 {
			t.Fatalf("%d of %d unfixable lines were moved", moved, len(out)-cut)
		}
	})
}

// Align never changes count, text or order and never moves a line beyond MaxShift.
func TestAlignInvariantsProperty(t *testing.T) {
	for seed := uint64(1); seed <= 40; seed++ {
		r := &rng{seed * 977}
		n := 5 + int(r.next()%200)
		ref := track(n, seed, r.between(0, 60*time.Second))
		target := slices.Clone(ref)
		switch seed % 4 {
		case 0:
			target = shifted(target, r.between(-4*time.Second, 4*time.Second))
		case 1:
			target = jitter(target, seed, int(r.next()%80))
		case 2:
			target = track(n+int(r.next()%20), seed+1000, 0) // unrelated track
		case 3:
			target = shifted(jitter(target, seed, 50), r.between(-time.Second, time.Second))
			slices.Reverse(target[:n/3]) // out of file order at the start
		}
		limit := r.between(500*ms, 5*time.Second)
		out, rep := Align(target, ref, Options{MaxShift: limit})
		checkInvariants(t, target, out, limit)
		if rep.Matched > len(target) || rep.Corrected > len(target) {
			t.Fatalf("seed %d: report %+v", seed, rep)
		}
		again, rep2 := Align(target, ref, Options{MaxShift: limit})
		if !slices.Equal(out, again) || rep != rep2 {
			t.Fatalf("seed %d: not deterministic", seed)
		}
	}
}

func TestOptionsDefaults(t *testing.T) {
	o := Options{}.withDefaults(1000)
	if o.MaxShift != 3*time.Second || o.OkMedian != 200*ms || o.OkOutsidePct != 15 || o.MinMatches != 300 {
		t.Fatalf("%+v", o)
	}
	if got := (Options{}).withDefaults(10).MinMatches; got != 20 {
		t.Fatalf("MinMatches for 10 lines = %d, want 20", got)
	}
}
