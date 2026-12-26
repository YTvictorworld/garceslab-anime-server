// Package timing measures and corrects subtitle timing by aligning one track against a
// reference track of the same episode, without touching the text (Garceslab Anime:
// subtitle translation, plan Addendum 4: an official Spanish track irregularly timed
// while the English track of the same file was right). It also carries a translation
// made on one release over to another release of the same episode by matching equal
// source lines (plan A3.12, see MatchText and Shift).
//
// Time matching needs no text: a global offset is found by maximising the overlap of
// the shifted target intervals with the reference intervals, a local offset is found
// in a window around every line as the shift at which most starts and ends coincide,
// and target lines are then paired with reference lines by a monotone matching (no
// crossing pairs) that first maximises the number of pairs and then minimises how far
// each pair is from its local offset. Where no shift within MaxShift makes the lines
// coincide (a jump larger than MaxShift), lines stay unmatched and unchanged rather
// than being paired with their neighbours: Matched < Total tells. Everything is
// deterministic.
package timing

import (
	"slices"
	"time"
)

// Cue is one subtitle line. Text is plain (tags removed) and may be empty when unknown;
// time matching never reads it.
type Cue struct {
	Start, End time.Duration
	Text       string
}

// Mode says what Align did.
type Mode string

const (
	// ModeOK: the track was already well timed; nothing changed.
	ModeOK Mode = "ok"
	// ModeConstant: every line was shifted by the same amount.
	ModeConstant Mode = "constant"
	// ModePiecewise: every line was moved toward its own reference line.
	ModePiecewise Mode = "piecewise"
	// ModeNone: not enough lines matched the reference; nothing changed.
	ModeNone Mode = "none"
)

// Report describes how a target track lines up with its reference.
type Report struct {
	// Matched target lines paired with a reference line, of Total. A low share means
	// parts of the track could not be lined up (other content, or off by more than
	// MaxShift) and were left as they were.
	Matched int
	Total   int

	// Median is the median of target.Start - reference.Start over matched pairs, before
	// correction (positive: the target is late).
	Median time.Duration
	// Spread is the median absolute deviation of those deltas around Median, before.
	Spread time.Duration
	// OutsidePct is the share (0–100) of matched lines more than 0.5 s off, before.
	OutsidePct float64
	// AfterOutsidePct is the same share after correction.
	AfterOutsidePct float64
	// WithinPctAfter is the share (0–100) of matched lines within ±0.3 s of their
	// reference after correction (the plan's metric).
	WithinPctAfter float64

	Mode      Mode
	Corrected int // lines whose start or end changed
}

// Options tunes Measure and Align. Zero fields take their defaults.
type Options struct {
	// MaxShift bounds how far a line may move and how far apart a pair may be
	// (default 3 s).
	MaxShift time.Duration
	// OkMedian: a track whose |Median| is below it (and OutsidePct below OkOutsidePct)
	// is left alone (default 0.2 s).
	OkMedian time.Duration
	// OkOutsidePct: see OkMedian (default 15). It is also the most a constant shift may
	// leave outside 0.5 s to be chosen over a per-line correction.
	OkOutsidePct float64
	// MinMatches: fewer pairs than this gives ModeNone (default the larger of 20 and
	// 30 % of the target lines).
	MinMatches int
}

const (
	defaultMaxShift     = 3 * time.Second
	defaultOkMedian     = 200 * time.Millisecond
	defaultOkOutsidePct = 15
	defaultMinMatches   = 20
	defaultMinShare     = 30 // percent of target lines

	outsideLimit   = 500 * time.Millisecond // "outside" a line is off by more than this
	withinLimit    = 300 * time.Millisecond // "within" a line is off by at most this
	constantSpread = 250 * time.Millisecond // below this spread the offset is constant
	deadband       = 40 * time.Millisecond  // per-line shifts smaller than one frame are dropped
)

func (o Options) withDefaults(total int) Options {
	if o.MaxShift <= 0 {
		o.MaxShift = defaultMaxShift
	}
	if o.OkMedian <= 0 {
		o.OkMedian = defaultOkMedian
	}
	if o.OkOutsidePct <= 0 {
		o.OkOutsidePct = defaultOkOutsidePct
	}
	if o.MinMatches <= 0 {
		o.MinMatches = max(defaultMinMatches, (total*defaultMinShare+99)/100)
	}
	return o
}

// Measure pairs target cues with reference cues by time (overlap and order, no text)
// and reports how they line up. The After fields and Mode tell what Align would do.
func Measure(target, reference []Cue, opts Options) Report {
	_, rep := Align(target, reference, opts)
	return rep
}

// Align returns corrected copies of the target cues (same order, count and text) and
// the report.
//
//   - Already good (|Median| < OkMedian and OutsidePct < OkOutsidePct): unchanged, ModeOK.
//   - Constant offset (Spread < 0.25 s and the shift leaves fewer than OkOutsidePct lines
//     outside): every line shifted by -Median, ModeConstant.
//   - Otherwise every matched line moves to its reference start (never more than
//     MaxShift), unmatched lines take a shift interpolated from their neighbours, no
//     line starts before the line it followed, durations are kept and an end that did
//     not overlap the next line is clamped to the next start. ModePiecewise.
//   - Fewer than MinMatches pairs: unchanged, ModeNone.
//
// Cues are taken in the given (file) order; the reference may be in any order.
func Align(target, reference []Cue, opts Options) ([]Cue, Report) {
	opts = opts.withDefaults(len(target))
	out := slices.Clone(target)
	rep := Report{Total: len(target), Mode: ModeNone}
	if len(target) == 0 || len(reference) == 0 {
		return out, rep
	}
	refs := sortedByStart(reference)
	pairs := pairUp(target, refs, opts.MaxShift)
	rep.Matched = len(pairs)
	if len(pairs) == 0 {
		return out, rep
	}

	deltas := make([]time.Duration, len(pairs))
	for k, p := range pairs {
		deltas[k] = target[p.t].Start - refs[p.r].Start
	}
	rep.Median = median(deltas)
	rep.Spread = medianAbsDev(deltas, rep.Median)
	rep.OutsidePct = pctAbove(deltas, outsideLimit)

	finish := func(c []Cue, mode Mode) ([]Cue, Report) {
		rep.Mode = mode
		rep.AfterOutsidePct, rep.WithinPctAfter = afterStats(c, refs, pairs)
		rep.Corrected = changed(target, c)
		return c, rep
	}

	if rep.Matched < opts.MinMatches {
		return finish(out, ModeNone)
	}
	if abs(rep.Median) < opts.OkMedian && rep.OutsidePct < opts.OkOutsidePct {
		return finish(out, ModeOK)
	}
	if rep.Spread < constantSpread {
		shifted := shiftAll(target, clamp(-rep.Median, opts.MaxShift))
		if outside, _ := afterStats(shifted, refs, pairs); outside < opts.OkOutsidePct {
			return finish(shifted, ModeConstant)
		}
	}
	return finish(piecewise(target, refs, pairs, opts.MaxShift), ModePiecewise)
}

// afterStats returns the share of pairs off by more than outsideLimit and the share
// within withinLimit, with the target times taken from c.
func afterStats(c, refs []Cue, pairs []pair) (outside, within float64) {
	if len(pairs) == 0 {
		return 0, 0
	}
	var o, w int
	for _, p := range pairs {
		d := abs(c[p.t].Start - refs[p.r].Start)
		if d > outsideLimit {
			o++
		}
		if d <= withinLimit {
			w++
		}
	}
	n := float64(len(pairs))
	return 100 * float64(o) / n, 100 * float64(w) / n
}

func changed(a, b []Cue) int {
	n := 0
	for i := range a {
		if a[i].Start != b[i].Start || a[i].End != b[i].End {
			n++
		}
	}
	return n
}

// shiftAll moves every cue by d, keeping starts at or after zero (and durations).
func shiftAll(c []Cue, d time.Duration) []Cue {
	out := slices.Clone(c)
	for i := range out {
		dur := out[i].End - out[i].Start
		out[i].Start = max(out[i].Start+d, 0)
		out[i].End = out[i].Start + dur
	}
	return out
}

// piecewise moves each matched line to its reference start (within maxShift),
// interpolates the shift of unmatched lines, keeps the order and the durations.
func piecewise(target, refs []Cue, pairs []pair, maxShift time.Duration) []Cue {
	n := len(target)
	shift := make([]time.Duration, n)
	known := make([]bool, n)
	for _, p := range pairs {
		s := clamp(refs[p.r].Start-target[p.t].Start, maxShift)
		if abs(s) < deadband {
			s = 0
		}
		shift[p.t], known[p.t] = s, true
	}
	interpolate(target, shift, known)

	starts := make([]time.Duration, n)
	for i := range target {
		s := max(target[i].Start+shift[i], 0)
		if i > 0 && target[i].Start >= target[i-1].Start && s < starts[i-1] {
			s = starts[i-1] // never start before the line it followed
		}
		starts[i] = s
	}
	out := slices.Clone(target)
	for i := range out {
		end := starts[i] + (target[i].End - target[i].Start)
		if i+1 < n && target[i].End <= target[i+1].Start && end > starts[i+1] && starts[i+1] > starts[i] {
			end = starts[i+1] // it did not overlap the next line before; it does not now
		}
		out[i].Start, out[i].End = starts[i], end
	}
	return out
}

// interpolate fills the shift of lines without a pair, linearly in time between the
// nearest paired lines before and after (in file order), or copies the nearest one.
func interpolate(c []Cue, shift []time.Duration, known []bool) {
	n := len(c)
	next := make([]int, n+1)
	next[n] = -1
	for i := n - 1; i >= 0; i-- {
		next[i] = next[i+1]
		if known[i] {
			next[i] = i
		}
	}
	prev := -1
	for i := range n {
		if known[i] {
			prev = i
			continue
		}
		q := next[i]
		switch {
		case prev < 0 && q < 0:
			shift[i] = 0
		case prev < 0:
			shift[i] = shift[q]
		case q < 0:
			shift[i] = shift[prev]
		default:
			span := float64(c[q].Start - c[prev].Start)
			f := 0.0
			if span > 0 {
				f = float64(c[i].Start-c[prev].Start) / span
				f = min(max(f, 0), 1)
			}
			shift[i] = shift[prev] + time.Duration(f*float64(shift[q]-shift[prev]))
		}
	}
}
