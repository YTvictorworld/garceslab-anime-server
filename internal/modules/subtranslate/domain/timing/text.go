package timing

import (
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

// TextMatch pairs the lines of two releases of the same episode that carry the same
// source text (plan A3.12).
type TextMatch struct {
	Ratio    float64       // matched lines / len(a)
	Pairs    [][2]int      // {index in a, index in b}, increasing in both
	Offset   time.Duration // median of b.Start - a.Start over the pairs
	Constant bool          // one offset fits all pairs (deviation < 0.25 s)
	Segments []Segment     // runs of a with their own offset, covering all of a; nil without pairs
}

// Segment is a run of lines of a that share one offset.
type Segment struct {
	FromA, ToA int // index range in a, inclusive
	Offset     time.Duration
}

const (
	segmentJump    = time.Second // an offset change larger than this between pairs starts a segment
	segmentMinSize = 3           // shorter runs are noise and join the previous segment
)

// normText keeps only letters and digits, lower-cased.
func normText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// MatchText pairs lines of a and b whose normalised text (lower case, letters and
// digits only) is equal, in order (a longest common subsequence), and measures the
// offset between them: one constant offset or one per segment when b has extra or
// missing material (a recap, a cut) that makes the offset jump.
func MatchText(a, b []Cue) TextMatch {
	pairs := lcsPairs(a, b)
	m := TextMatch{Pairs: pairs}
	if len(a) > 0 {
		m.Ratio = float64(len(pairs)) / float64(len(a))
	}
	if len(pairs) == 0 {
		return m
	}
	offs := make([]time.Duration, len(pairs))
	for k, p := range pairs {
		offs[k] = b[p[1]].Start - a[p[0]].Start
	}
	m.Offset = median(offs)
	m.Segments = segments(pairs, offs, len(a))
	m.Constant = len(m.Segments) == 1 && medianAbsDev(offs, m.Offset) < constantSpread
	if m.Constant {
		m.Segments[0].Offset = m.Offset
	}
	return m
}

// lcsPairs is a longest common subsequence of the normalised texts (Hunt–Szymanski:
// a longest increasing subsequence over the equal-text pairs). Empty texts never match.
func lcsPairs(a, b []Cue) [][2]int {
	where := map[string][]int{}
	for j, c := range b {
		if t := normText(c.Text); t != "" {
			where[t] = append(where[t], j)
		}
	}
	type node struct{ i, j, prev int }
	var nodes []node
	var tails []int // tails[k]: node ending the best increasing run of length k+1
	for i, c := range a {
		t := normText(c.Text)
		if t == "" {
			continue
		}
		js := where[t]
		for x := len(js) - 1; x >= 0; x-- { // descending, so one a line takes one b line
			j := js[x]
			k := sort.Search(len(tails), func(k int) bool { return nodes[tails[k]].j >= j })
			prev := -1
			if k > 0 {
				prev = tails[k-1]
			}
			nodes = append(nodes, node{i, j, prev})
			if k == len(tails) {
				tails = append(tails, len(nodes)-1)
			} else {
				tails[k] = len(nodes) - 1
			}
		}
	}
	if len(tails) == 0 {
		return nil
	}
	out := make([][2]int, len(tails))
	for k, id := len(tails)-1, tails[len(tails)-1]; id >= 0; k, id = k-1, nodes[id].prev {
		out[k] = [2]int{nodes[id].i, nodes[id].j}
	}
	return out
}

// segments groups consecutive pairs whose offsets do not jump by more than
// segmentJump, folds runs shorter than segmentMinSize into their neighbour, merges
// neighbours with nearly equal offsets and spreads the result over all of a.
func segments(pairs [][2]int, offs []time.Duration, n int) []Segment {
	type group struct{ from, to int } // pair indexes, inclusive
	var groups []group
	for k := range pairs {
		if k == 0 || abs(offs[k]-offs[k-1]) > segmentJump {
			groups = append(groups, group{k, k})
			continue
		}
		groups[len(groups)-1].to = k
	}
	// Fold short runs (one badly timed line, …) into the previous run, or the next.
	for k := 0; k < len(groups) && len(groups) > 1; {
		if groups[k].to-groups[k].from+1 >= segmentMinSize {
			k++
			continue
		}
		if k > 0 {
			groups[k-1].to = groups[k].to
		} else {
			groups[1].from = groups[0].from
		}
		groups = slices.Delete(groups, k, k+1)
		k = max(k-1, 0)
	}
	medianOf := func(g group) time.Duration { return median(offs[g.from : g.to+1]) }
	for k := 1; k < len(groups); {
		if abs(medianOf(groups[k])-medianOf(groups[k-1])) <= constantSpread {
			groups[k-1].to = groups[k].to
			groups = slices.Delete(groups, k, k+1)
			continue
		}
		k++
	}
	out := make([]Segment, len(groups))
	for k, g := range groups {
		out[k] = Segment{FromA: pairs[g.from][0], ToA: n - 1, Offset: medianOf(g)}
		if k == 0 {
			out[k].FromA = 0
		}
		if k > 0 {
			out[k-1].ToA = out[k].FromA - 1
		}
	}
	return out
}

// Shift moves the cues of a by the offsets of m (one constant offset, or each
// segment's own) so they play on release b; starts stay at or after zero. Without
// pairs a is returned unchanged.
func Shift(a []Cue, m TextMatch) []Cue {
	out := slices.Clone(a)
	if len(m.Pairs) == 0 {
		return out
	}
	for i := range out {
		d := m.Offset
		if !m.Constant {
			for _, s := range m.Segments {
				if i >= s.FromA && i <= s.ToA {
					d = s.Offset
					break
				}
			}
		}
		dur := out[i].End - out[i].Start
		out[i].Start = max(out[i].Start+d, 0)
		out[i].End = out[i].Start + dur
	}
	return out
}
