package timing

import (
	"slices"
	"sort"
	"time"
)

const (
	offsetStep  = 20 * time.Millisecond // grid of the offset search
	localWindow = 30 * time.Second      // half-width of the window for a line's local offset
	// A pair scores pairBase·MaxShift minus its cost (capped at (pairBase-1)·MaxShift), so
	// one more pair always beats any saving in cost: the matching first maximises the
	// number of pairs, then minimises their distance to the local offset.
	pairBase = 10
	// durationWeight divides the duration difference of a pair before adding it to the
	// cost: equal durations break ties between neighbouring candidates.
	durationWeight = 4
	// A pair far from its local offset (more than pairTolerance) is accepted only when
	// its start and end moved together (durations within pairTolerance): a line that
	// is early as a whole. Otherwise neighbouring lines of another alignment, which
	// rarely have the same duration, would pass for pairs.
	pairTolerance = 500 * time.Millisecond
	// A local offset is trusted when at least trustPct % of the lines in its window
	// start within coincideTol of a reference start once shifted (two dense tracks
	// overlap a lot by chance at any offset; starts coincide only at the right one).
	// Lines with an untrusted local offset only take near-exact pairs (start and
	// duration within coincideTol), so a jump beyond MaxShift stays unmatched and shows
	// in the report instead of pairing lines with their neighbours.
	coincideTol = 200 * time.Millisecond
	trustPct    = 40
	trustMin    = 2
)

// pair links target[t] (file order) with refs[r] (sorted by start).
type pair struct{ t, r int }

// span is a half-open time interval [s, e).
type span struct{ s, e time.Duration }

// union merges the intervals of cues sorted by start into disjoint sorted spans.
func union(sorted []Cue) []span {
	var out []span
	for _, c := range sorted {
		if c.End <= c.Start {
			continue
		}
		if n := len(out); n > 0 && c.Start <= out[n-1].e {
			out[n-1].e = max(out[n-1].e, c.End)
			continue
		}
		out = append(out, span{c.Start, c.End})
	}
	return out
}

// overlap is the length of [s, e) covered by the disjoint sorted spans u.
func overlap(s, e time.Duration, u []span) time.Duration {
	k := sort.Search(len(u), func(i int) bool { return u[i].e > s })
	var total time.Duration
	for ; k < len(u) && u[k].s < e; k++ {
		total += min(e, u[k].e) - max(s, u[k].s)
	}
	return total
}

// bestOffset returns the correction c in [-limit, limit] (offsetStep grid) that
// maximises the overlap of the spans shifted by c with ref, and that overlap. Ties go
// to the c closest to prefer, then to the smaller c.
func bestOffset(spans, ref []span, limit, prefer time.Duration) (time.Duration, time.Duration) {
	steps := int(limit / offsetStep)
	var bestC, bestTotal time.Duration
	first := true
	for k := -steps; k <= steps; k++ {
		c := time.Duration(k) * offsetStep
		var total time.Duration
		for _, sp := range spans {
			total += overlap(sp.s+c, sp.e+c, ref)
		}
		if first || total > bestTotal || (total == bestTotal && abs(c-prefer) < abs(bestC-prefer)) {
			bestC, bestTotal, first = c, total, false
		}
	}
	return bestC, bestTotal
}

// localOffsets estimates, for every target line, the correction at which the starts
// and ends of the target lines within localWindow of it best coincide with reference
// starts and ends (see bestLocal), and whether that offset is trusted (see trustPct).
// Where nothing coincides at any offset it falls back to the global correction, the
// one that maximises the overlap of the two tracks.
func localOffsets(target, refs []Cue, limit time.Duration) ([]time.Duration, []bool) {
	sorted := sortedByStart(target)
	global, _ := bestOffset(union(sorted), union(refs), limit, 0)
	refStarts := make([]time.Duration, len(refs))
	refEnds := make([]time.Duration, len(refs))
	for j, r := range refs {
		refStarts[j], refEnds[j] = r.Start, r.End
	}
	slices.Sort(refEnds)

	out := make([]time.Duration, len(target))
	trusted := make([]bool, len(target))
	for i, c := range target {
		lo := sort.Search(len(sorted), func(k int) bool { return sorted[k].Start >= c.Start-localWindow })
		hi := sort.Search(len(sorted), func(k int) bool { return sorted[k].Start > c.Start+localWindow })
		win := sorted[lo:hi]
		off, score := bestLocal(win, refStarts, refEnds, limit, global)
		out[i] = global
		if score > 0 {
			out[i] = off
		}
		n := 0
		for _, w := range win {
			if nearest(w.Start+out[i], refStarts) <= coincideTol {
				n++
			}
		}
		trusted[i] = n >= trustMin && n*100 >= trustPct*len(win)
	}
	return out, trusted
}

// bestLocal returns the correction c in [-limit, limit] (offsetStep grid) maximising
// the sum, over the window's starts and ends shifted by c, of coincideTol minus the
// distance to the nearest reference start (end), when positive: a triangular kernel
// that peaks where many lines line up exactly. Ties go to the c closest to prefer,
// then the smaller c.
func bestLocal(win []Cue, refStarts, refEnds []time.Duration, limit, prefer time.Duration) (time.Duration, time.Duration) {
	steps := int(limit / offsetStep)
	var bestC, bestScore time.Duration
	first := true
	for k := -steps; k <= steps; k++ {
		c := time.Duration(k) * offsetStep
		var score time.Duration
		for _, w := range win {
			score += max(coincideTol-nearest(w.Start+c, refStarts), 0)
			score += max(coincideTol-nearest(w.End+c, refEnds), 0)
		}
		if first || score > bestScore || (score == bestScore && abs(c-prefer) < abs(bestC-prefer)) {
			bestC, bestScore, first = c, score, false
		}
	}
	return bestC, bestScore
}

// nearest is the distance from t to the closest value of the sorted ts (a large value
// when ts is empty).
func nearest(t time.Duration, ts []time.Duration) time.Duration {
	k := sort.Search(len(ts), func(j int) bool { return ts[j] >= t })
	best := time.Duration(1<<62 - 1)
	if k < len(ts) {
		best = ts[k] - t
	}
	if k > 0 {
		best = min(best, t-ts[k-1])
	}
	return best
}

// pairUp pairs target lines (file order) with reference lines (sorted by start): a
// monotone one-to-one matching (no crossing pairs) between lines at most limit apart
// that maximises the number of pairs, then minimises the distance of each pair from
// the line's local offset (plus a little for different durations). A pair more than
// pairTolerance from the local offset must keep the duration (see pairTolerance), and
// a line whose local offset is not trusted only takes a near-exact pair. A line split in
// two in one track leaves one piece unpaired; Align then shifts it like its
// neighbours.
func pairUp(target, refs []Cue, limit time.Duration) []pair {
	local, trusted := localOffsets(target, refs, limit)
	starts := make([]time.Duration, len(refs))
	for j, r := range refs {
		starts[j] = r.Start
	}

	type cell struct {
		t, r   int
		total  int64
		parent int
	}
	var cells []cell
	fen := newFenwick(len(refs))
	base := int64(pairBase) * int64(limit)
	maxCost := int64(pairBase-1) * int64(limit)
	for i, t := range target {
		lo := sort.Search(len(starts), func(j int) bool { return starts[j] >= t.Start-limit })
		hi := sort.Search(len(starts), func(j int) bool { return starts[j] > t.Start+limit })
		row := len(cells)
		for j := lo; j < hi; j++ {
			r := refs[j]
			off := abs(r.Start - t.Start - local[i])
			durDiff := abs((r.End - r.Start) - (t.End - t.Start))
			if off > pairTolerance && durDiff > pairTolerance {
				continue
			}
			if !trusted[i] && (off > coincideTol || durDiff > coincideTol) {
				continue
			}
			cost := int64(off) + int64(durDiff)/durationWeight
			cost = min(cost, maxCost)
			prevTotal, prevID := fen.query(j)
			cells = append(cells, cell{t: i, r: j, total: prevTotal + base - cost, parent: prevID})
		}
		// Only after the row: a line pairs with one reference line at most.
		for id := row; id < len(cells); id++ {
			fen.update(cells[id].r, cells[id].total, id)
		}
	}

	best := -1
	for id, c := range cells {
		if best < 0 || c.total > cells[best].total {
			best = id
		}
	}
	var rev []pair
	for id := best; id >= 0; id = cells[id].parent {
		rev = append(rev, pair{cells[id].t, cells[id].r})
	}
	out := make([]pair, len(rev))
	for k, p := range rev {
		out[len(rev)-1-k] = p
	}
	return out
}

// fenwick answers "best (total, id) among positions < j" with point updates. Ties go
// to the smaller id, so the result does not depend on the update order.
type fenwick struct {
	total []int64
	id    []int
}

func newFenwick(n int) *fenwick {
	f := &fenwick{total: make([]int64, n+1), id: make([]int, n+1)}
	for i := range f.id {
		f.id[i] = -1
	}
	return f
}

func better(t1 int64, id1 int, t2 int64, id2 int) bool {
	if id2 < 0 {
		return id1 >= 0
	}
	if id1 < 0 {
		return false
	}
	return t1 > t2 || (t1 == t2 && id1 < id2)
}

func (f *fenwick) update(pos int, total int64, id int) {
	for i := pos + 1; i < len(f.total); i += i & -i {
		if better(total, id, f.total[i], f.id[i]) {
			f.total[i], f.id[i] = total, id
		}
	}
}

// query returns the best entry at positions [0, j); (0, -1) when there is none.
func (f *fenwick) query(j int) (int64, int) {
	var t int64
	id := -1
	for i := j; i > 0; i -= i & -i {
		if better(f.total[i], f.id[i], t, id) {
			t, id = f.total[i], f.id[i]
		}
	}
	return t, id
}
