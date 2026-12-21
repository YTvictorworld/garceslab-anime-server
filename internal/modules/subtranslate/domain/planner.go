package domain

import (
	"math"
	"sort"
	"time"
)

// The planner's windows (plan §6bis and Adenda 3, A3.6).
const (
	// UrgentBefore and UrgentAfter make the urgent window [p − 2 s, p + 40 s] around a
	// viewer's position p (W0 at the start, and after a seek).
	UrgentBefore = 2 * time.Second
	UrgentAfter  = 40 * time.Second
	// AheadTarget is how far ahead of each viewer the translation tries to stay.
	AheadTarget = 180 * time.Second
	// BufferTarget is the cushion after which the GPU may go to gaps and other jobs.
	BufferTarget = 600 * time.Second
	// UrgentMaxLines is the size of the urgent window's work (split between the slots).
	UrgentMaxLines = 12
	// AheadInfinite is the ahead of a viewer with everything after it translated.
	AheadInfinite = time.Duration(math.MaxInt64)
)

// PlanLine is a translatable line of a job, in time order (Index is its position).
type PlanLine struct {
	Index int
	Start time.Duration
	End   time.Duration
}

// Viewer is a device watching the episode of a job: its position and whether it paused.
type Viewer struct {
	Position time.Duration
	Paused   bool
}

// Need says how badly a job wants the GPU now; lower is more urgent.
type Need int

// The needs, in order (A3.11): every viewer's urgent window first, then 180 s ahead for the
// one with least, then the 600 s cushion, then the gaps; a job nobody watches finishes after
// that ("rest").
const (
	NeedUrgent Need = iota
	NeedAhead
	NeedBuffer
	NeedGaps
	NeedRest
	NeedNone // everything is done or in flight
)

func (n Need) String() string {
	return [...]string{"urgent", "ahead", "buffer", "gaps", "rest", "none"}[n]
}

// Chunk is the next piece of work of a job: line indexes (consecutive in time, none done or
// in flight) and why they were chosen.
type Chunk struct {
	Lines []int
	Need  Need
}

// PlanInput is a job's state for the planner.
type PlanInput struct {
	Lines    []PlanLine
	Done     []bool // by line index
	InFlight []bool // by line index
	Viewers  []Viewer
	// ChunkLines is the size of a normal chunk (AdaptiveChunkLines).
	ChunkLines int
	// Slots is how many requests the LLM runs at once; the urgent window is split
	// between them.
	Slots int
}

func (in PlanInput) free(i int) bool {
	return !in.Done[i] && (in.InFlight == nil || !in.InFlight[i])
}

// Ahead is how many seconds are translated without a hole after position p: the start of
// the first line not done that is still to come (or on screen), minus p. Everything done
// after p: AheadInfinite.
func Ahead(lines []PlanLine, done []bool, p time.Duration) time.Duration {
	for i, l := range lines {
		if l.End <= p {
			continue
		}
		if !done[i] {
			if l.Start <= p {
				return 0
			}
			return l.Start - p
		}
	}
	return AheadInfinite
}

// NextChunk picks the next chunk of a job (A3.6):
//  1. urgent: the first lines not done in some viewer's window [p − 2 s, p + 40 s], least
//     ahead first; at most UrgentMaxLines split between the slots;
//  2. ahead: the first lines not done after p until 180 s are done ahead;
//  3. buffer: the same until 600 s;
//  4. gaps: the nearest hole behind a viewer, then the rest from the beginning;
//     with nobody watching ("rest"), from the beginning.
func NextChunk(in PlanInput) (Chunk, bool) {
	if len(in.Lines) == 0 {
		return Chunk{}, false
	}
	size := in.ChunkLines
	if size < 1 {
		size = 8
	}
	slots := in.Slots
	if slots < 1 {
		slots = 1
	}
	urgentSize := UrgentMaxLines / slots
	if urgentSize < 1 {
		urgentSize = 1
	}
	viewers := in.byLeastAhead()
	for _, v := range viewers {
		if c := in.urgent(v.Position, urgentSize); len(c) > 0 {
			return Chunk{Lines: c, Need: NeedUrgent}, true
		}
	}
	for _, target := range []struct {
		limit time.Duration
		need  Need
	}{{AheadTarget, NeedAhead}, {BufferTarget, NeedBuffer}} {
		for _, v := range viewers {
			if Ahead(in.Lines, in.Done, v.Position) >= target.limit {
				continue
			}
			if c := in.forward(v.Position, size); len(c) > 0 {
				return Chunk{Lines: c, Need: target.need}, true
			}
		}
	}
	if len(viewers) > 0 {
		for _, v := range viewers {
			if c := in.behind(v.Position, size); len(c) > 0 {
				return Chunk{Lines: c, Need: NeedGaps}, true
			}
		}
		if c := in.forward(-1, size); len(c) > 0 {
			return Chunk{Lines: c, Need: NeedGaps}, true
		}
		return Chunk{}, false
	}
	if c := in.forward(-1, size); len(c) > 0 {
		return Chunk{Lines: c, Need: NeedRest}, true
	}
	return Chunk{}, false
}

// JobNeed is the need of the job's next chunk without choosing it (NeedNone: nothing left
// to start).
func JobNeed(in PlanInput) Need {
	c, ok := NextChunk(in)
	if !ok {
		return NeedNone
	}
	return c.Need
}

// MinAhead is the least ahead among the viewers (AheadInfinite without viewers).
func MinAhead(lines []PlanLine, done []bool, viewers []Viewer) time.Duration {
	min := AheadInfinite
	for _, v := range viewers {
		if a := Ahead(lines, done, v.Position); a < min {
			min = a
		}
	}
	return min
}

func (in PlanInput) byLeastAhead() []Viewer {
	vs := append([]Viewer(nil), in.Viewers...)
	sort.SliceStable(vs, func(i, j int) bool {
		return Ahead(in.Lines, in.Done, vs[i].Position) < Ahead(in.Lines, in.Done, vs[j].Position)
	})
	return vs
}

// urgent: free lines that overlap [p − 2 s, p + 40 s], consecutive from the first one.
func (in PlanInput) urgent(p time.Duration, max int) []int {
	from, to := p-UrgentBefore, p+UrgentAfter
	var out []int
	for i, l := range in.Lines {
		if l.End < from || l.Start > to {
			if len(out) > 0 && l.Start > to {
				break
			}
			continue
		}
		if !in.free(i) {
			if len(out) > 0 {
				break
			}
			continue
		}
		out = append(out, i)
		if len(out) == max {
			break
		}
	}
	return out
}

// forward: the first run of free lines that end after p, at most max lines.
func (in PlanInput) forward(p time.Duration, max int) []int {
	var out []int
	for i, l := range in.Lines {
		if l.End <= p {
			continue
		}
		if !in.free(i) {
			if len(out) > 0 {
				break
			}
			continue
		}
		out = append(out, i)
		if len(out) == max {
			break
		}
	}
	return out
}

// behind: the free run nearest behind p, its last max lines (so the hole closes from the
// side the viewer would go back to).
func (in PlanInput) behind(p time.Duration, max int) []int {
	last := -1
	for i := len(in.Lines) - 1; i >= 0; i-- {
		if in.Lines[i].End > p {
			continue
		}
		if in.free(i) {
			last = i
			break
		}
	}
	if last < 0 {
		return nil
	}
	first := last
	for first > 0 && in.free(first-1) && last-first+1 < max {
		first--
	}
	out := make([]int, 0, last-first+1)
	for i := first; i <= last; i++ {
		out = append(out, i)
	}
	return out
}

// Overlaps reports whether a chunk touches some viewer's urgent window. A seek cancels an
// in-flight chunk that doesn't (A3.6); one that does is left to finish.
func Overlaps(lines []PlanLine, chunk []int, viewers []Viewer) bool {
	for _, v := range viewers {
		from, to := v.Position-UrgentBefore, v.Position+UrgentAfter
		for _, i := range chunk {
			if l := lines[i]; l.End >= from && l.Start <= to {
				return true
			}
		}
	}
	return false
}

// AdaptiveChunkLines sizes a chunk so a request takes about 6 s (plan §6bis):
// clamp(round(tps × 6 / tokens per line), 8, 40). Unknown speed: 13 lines (45 tok/s).
func AdaptiveChunkLines(tokensPerSecond, tokensPerLine float64) int {
	if tokensPerSecond <= 0 || tokensPerLine <= 0 {
		return 13
	}
	n := int(math.Round(tokensPerSecond * 6 / tokensPerLine))
	if n < 8 {
		return 8
	}
	if n > 40 {
		return 40
	}
	return n
}
