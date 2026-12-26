package domain

import (
	"testing"
	"time"
)

// lines every 4 s for a 24-minute episode (360 lines), each 3 s long.
func episodeLines() []PlanLine {
	var out []PlanLine
	for i := 0; i < 360; i++ {
		s := time.Duration(i) * 4 * time.Second
		out = append(out, PlanLine{Index: i, Start: s, End: s + 3*time.Second})
	}
	return out
}

func at(m, s int) time.Duration { return time.Duration(m)*time.Minute + time.Duration(s)*time.Second }

func markDone(done []bool, c Chunk) {
	for _, i := range c.Lines {
		done[i] = true
	}
}

func TestPlannerStartsAtTheViewerAndGoesAhead(t *testing.T) {
	lines := episodeLines()
	done := make([]bool, len(lines))
	in := PlanInput{Lines: lines, Done: done, Viewers: []Viewer{{Position: 0}}, ChunkLines: 13, Slots: 2}
	c, ok := NextChunk(in)
	if !ok || c.Need != NeedUrgent || c.Lines[0] != 0 || len(c.Lines) != 6 {
		t.Fatalf("first chunk %+v: want the first 6 lines (W0 split in two slots)", c)
	}
	markDone(done, c)
	c, _ = NextChunk(in)
	if c.Need != NeedUrgent || c.Lines[0] != 6 || len(c.Lines) != 5 {
		t.Fatalf("second chunk %+v: want the rest of W0 (40 s are 11 lines)", c)
	}
	markDone(done, c)
	for Ahead(lines, done, 0) < AheadTarget {
		c, _ = NextChunk(in)
		if c.Need != NeedAhead {
			t.Fatalf("until 180 s ahead the need is 'ahead': %+v (ahead %v)", c, Ahead(lines, done, 0))
		}
		markDone(done, c)
	}
	c, _ = NextChunk(in)
	if c.Need != NeedBuffer {
		t.Fatalf("after 180 s the cushion: %+v", c)
	}
}

// Plan A3.5: the viewer jumps from 0:00 to 10:00 after a minute.
func TestPlannerSeekExample(t *testing.T) {
	lines := episodeLines()
	done := make([]bool, len(lines))
	for i := range lines {
		if lines[i].Start < at(1, 30) {
			done[i] = true // 0:00–1:30 already translated
		}
	}
	in := PlanInput{Lines: lines, Done: done, Viewers: []Viewer{{Position: at(10, 0)}}, ChunkLines: 13, Slots: 2}
	c, _ := NextChunk(in)
	if c.Need != NeedUrgent || lines[c.Lines[0]].End < at(9, 58) || lines[c.Lines[0]].Start > at(10, 0) {
		t.Fatalf("after the seek the next request is [9:58–10:40]: %+v starts at %v", c, lines[c.Lines[0]].Start)
	}
	// Drain urgent, ahead and buffer.
	for {
		c, _ = NextChunk(in)
		if c.Need > NeedBuffer {
			break
		}
		if lines[c.Lines[0]].Start < at(9, 56) {
			t.Fatalf("before the gaps nothing behind the viewer: %+v at %v", c, lines[c.Lines[0]].Start)
		}
		markDone(done, c)
	}
	if c.Need != NeedGaps {
		t.Fatalf("then the gaps: %+v", c)
	}
	last := c.Lines[len(c.Lines)-1]
	if lines[last].End > at(10, 0) || lines[last].Start < at(9, 40) {
		t.Fatalf("the gap nearest behind 10:00 first: ends at %v", lines[last].Start)
	}
	// Finish: everything gets done, nothing twice.
	seen := map[int]bool{}
	for {
		c, ok := NextChunk(in)
		if !ok {
			break
		}
		for _, i := range c.Lines {
			if seen[i] || done[i] {
				t.Fatalf("line %d chosen twice", i)
			}
			seen[i] = true
		}
		markDone(done, c)
	}
	for i, d := range done {
		if !d {
			t.Fatalf("line %d never translated", i)
		}
	}
}

func TestPlannerSkipsInFlightLines(t *testing.T) {
	lines := episodeLines()
	done := make([]bool, len(lines))
	inflight := make([]bool, len(lines))
	for i := 0; i < 6; i++ {
		inflight[i] = true
	}
	c, _ := NextChunk(PlanInput{Lines: lines, Done: done, InFlight: inflight, Viewers: []Viewer{{}}, ChunkLines: 13, Slots: 2})
	if c.Lines[0] != 6 || c.Need != NeedUrgent {
		t.Fatalf("the second slot takes the other half: %+v", c)
	}
}

func TestPlannerLeastAheadViewerFirst(t *testing.T) {
	lines := episodeLines()
	done := make([]bool, len(lines))
	for i := range lines {
		if lines[i].Start < at(5, 0) {
			done[i] = true
		}
	}
	// Viewer A at 0:00 has 5 minutes ahead; viewer B at 12:00 has nothing.
	c, _ := NextChunk(PlanInput{Lines: lines, Done: done, Viewers: []Viewer{{Position: 0}, {Position: at(12, 0)}}, ChunkLines: 13, Slots: 1})
	if c.Need != NeedUrgent || lines[c.Lines[0]].End < at(11, 58) {
		t.Fatalf("B's urgent window first: %+v", c)
	}
}

func TestPlannerNobodyWatchingGoesFromTheStart(t *testing.T) {
	lines := episodeLines()
	done := make([]bool, len(lines))
	done[0] = true
	c, _ := NextChunk(PlanInput{Lines: lines, Done: done, ChunkLines: 10})
	if c.Need != NeedRest || c.Lines[0] != 1 || len(c.Lines) != 10 {
		t.Fatalf("%+v", c)
	}
}

func TestAheadAndOverlaps(t *testing.T) {
	lines := episodeLines()
	done := make([]bool, len(lines))
	if a := Ahead(lines, done, at(1, 0)); a != 0 {
		t.Fatalf("nothing done: ahead %v", a)
	}
	for i := range done {
		done[i] = true
	}
	if a := Ahead(lines, done, 0); a != AheadInfinite {
		t.Fatalf("all done: %v", a)
	}
	if !Overlaps(lines, []int{150}, []Viewer{{Position: lines[150].Start}}) {
		t.Fatal("a chunk at the viewer overlaps")
	}
	if Overlaps(lines, []int{10}, []Viewer{{Position: lines[150].Start}}) {
		t.Fatal("a chunk far behind doesn't")
	}
}

func TestAdaptiveChunkLines(t *testing.T) {
	for _, c := range []struct {
		tps, tpl float64
		want     int
	}{{45, 20, 14}, {0, 20, 13}, {5, 20, 8}, {500, 20, 40}} {
		if got := AdaptiveChunkLines(c.tps, c.tpl); got != c.want {
			t.Errorf("AdaptiveChunkLines(%v, %v) = %d, want %d", c.tps, c.tpl, got, c.want)
		}
	}
}
