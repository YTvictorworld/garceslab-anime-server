package timing

import (
	"cmp"
	"slices"
	"time"
)

func abs(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// clamp limits d to [-limit, limit].
func clamp(d, limit time.Duration) time.Duration {
	return min(max(d, -limit), limit)
}

// median of ds (the lower middle for an even count, so it is always one of the values);
// zero when empty.
func median(ds []time.Duration) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	s := slices.Clone(ds)
	slices.Sort(s)
	return s[(len(s)-1)/2]
}

// medianAbsDev is the median of |d - m|.
func medianAbsDev(ds []time.Duration, m time.Duration) time.Duration {
	dev := make([]time.Duration, len(ds))
	for i, d := range ds {
		dev[i] = abs(d - m)
	}
	return median(dev)
}

// pctAbove is the share (0–100) of ds with |d| > limit.
func pctAbove(ds []time.Duration, limit time.Duration) float64 {
	if len(ds) == 0 {
		return 0
	}
	n := 0
	for _, d := range ds {
		if abs(d) > limit {
			n++
		}
	}
	return 100 * float64(n) / float64(len(ds))
}

// sortedByStart returns a copy of c sorted by start, then end (stable).
func sortedByStart(c []Cue) []Cue {
	s := slices.Clone(c)
	slices.SortStableFunc(s, func(a, b Cue) int {
		if r := cmp.Compare(a.Start, b.Start); r != 0 {
			return r
		}
		return cmp.Compare(a.End, b.End)
	})
	return s
}
