package cassette

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"weak"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// sizedFfmpeg is wholeFileFfmpeg writing 1000-byte segments.
func sizedFfmpeg(t *testing.T) string {
	t.Helper()
	return writeScript(t, "ffmpeg", `out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
i=$start
while [ "$i" -lt 6 ]; do
	f=$(printf "$out" "$i"); head -c 1000 /dev/zero > "$f"; echo "${f##*/}"; i=$((i+1))
done`)
}

func newCappedCassette(t *testing.T, perSession, total int64) *Cassette {
	t.Helper()
	logger := zerolog.Nop()
	c, err := New(&NewCassetteOptions{Logger: &logger, HwAccelKind: "cpu", AllowCPUVideoEncoding: true, TempOutDir: t.TempDir(),
		FfmpegPath: sizedFfmpeg(t), FfprobePath: writeScript(t, "ffprobe", sixKeyframes),
		SessionDiskCap: perSession, TotalDiskCap: total})
	require.NoError(t, err)
	t.Cleanup(c.Destroy)
	return c
}

// onDisk reports which of the session's six 480p segments are ready, with their file on disk.
func onDisk(t *testing.T, c *Cassette, key SessionKey) []bool {
	t.Helper()
	s := c.lookupSession(key)
	require.NotNil(t, s)
	p := pipelineOf(s, false)
	require.NotNil(t, p)
	out := make([]bool, 6)
	for seg := int32(0); seg < 6; seg++ {
		if p.segments.IsReady(seg) {
			_, err := os.Stat(p.segments.Path(seg))
			out[seg] = err == nil
		}
	}
	return out
}

// A session keeps at most its cap of segments: past it the oldest are removed first, never the
// one being played nor the next three (nor the one an ffmpeg just listed); a removed segment is
// made again when asked for.
func TestSessionDiskCap(t *testing.T) {
	c := newCappedCassette(t, 3500, 1<<30)
	src := remoteSource("session-disk", "/media/episode.mkv")
	keyedSegment(t, c, src, 0, "alex")
	waitKeyframesSaved(t, c, src.Hash)
	s := c.lookupSession(src.Key)

	// Playing segment 0: it and 1-3 are protected, so only 4 and 5 can go (5 once the ffmpeg that
	// was at it exited): over the cap rather than removing what is about to play.
	want := []bool{true, true, true, true, false, false}
	require.Eventually(t, func() bool {
		used, _ := c.settings.disk.usage(s)
		return used == 4000 && equalBools(onDisk(t, c, src.Key), want)
	}, 5*time.Second, 5*time.Millisecond, "on disk: %v", onDisk(t, c, src.Key))

	// The player seeks to 4: it is made again, and the oldest segments behind it go until the
	// session is within its cap.
	keyedSegment(t, c, src, 4, "alex")
	want = []bool{false, false, false, true, true, true}
	require.Eventually(t, func() bool {
		used, total := c.settings.disk.usage(s)
		return used == 3000 && total == used && equalBools(onDisk(t, c, src.Key), want)
	}, 5*time.Second, 5*time.Millisecond, "on disk: %v", onDisk(t, c, src.Key))

	// Closing the session drops its accounting.
	require.True(t, c.CloseSession(src.Key))
	used, total := c.settings.disk.usage(s)
	require.Zero(t, used)
	require.Zero(t, total)
}

func equalBools(a, b []bool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// All sessions together keep at most the total cap: the oldest unprotected segments of any
// session go first.
func TestTotalDiskCap(t *testing.T) {
	c := newCappedCassette(t, 1<<30, 9500)
	a := remoteSource("session-a", "/media/a.mkv")
	keyedSegment(t, c, a, 0, "alex")
	waitKeyframesSaved(t, c, a.Hash)
	sa := c.lookupSession(a.Key)
	require.Eventually(t, func() bool {
		used, _ := c.settings.disk.usage(sa)
		return used == 6000
	}, 5*time.Second, 5*time.Millisecond)

	b := remoteSource("session-b", "/media/b.mkv")
	keyedSegment(t, c, b, 0, "sam")
	waitKeyframesSaved(t, c, b.Hash)
	// A's 4 and 5 (the oldest unprotected) go first, then B's 4 once its ffmpeg moved on.
	require.Eventually(t, func() bool {
		_, total := c.settings.disk.usage(sa)
		return total == 9000 &&
			equalBools(onDisk(t, c, a.Key), []bool{true, true, true, true, false, false}) &&
			equalBools(onDisk(t, c, b.Key), []bool{true, true, true, true, false, true})
	}, 5*time.Second, 5*time.Millisecond, "A %v, B %v", onDisk(t, c, a.Key), onDisk(t, c, b.Key))
}

func TestSegmentTableUnmark(t *testing.T) {
	st := NewSegmentTable(2)
	require.False(t, st.Unmark(0, "a"), "not ready")
	require.True(t, st.MarkReady(0, 1, "a"))
	require.False(t, st.Unmark(0, "b"), "another file")
	require.True(t, st.Unmark(0, "a"))
	require.False(t, st.IsReady(0))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	require.Error(t, st.WaitFor(ctx, 0, nil))
	require.True(t, st.MarkReady(0, 2, "c"))
	require.False(t, st.Unmark(5, "c"))
}

// A segment reused by a newer pipeline (the session's pipelines were stopped, then a player came
// back) is protected by the newer pipeline's requests: before, only the pipeline that made it
// counted, so a reused segment could be unlinked between the request that got its path and the
// answer serving it.
func TestReusedSegmentsAreProtectedByTheirNewPipeline(t *testing.T) {
	c := newCappedCassette(t, 3500, 1<<30)
	src := remoteSource("session-reuse", "/media/episode.mkv")
	keyedSegment(t, c, src, 0, "alex")
	waitKeyframesSaved(t, c, src.Hash)
	s := c.lookupSession(src.Key)
	require.Eventually(t, func() bool {
		return equalBools(onDisk(t, c, src.Key), []bool{true, true, true, true, false, false})
	}, 5*time.Second, 5*time.Millisecond)

	<-s.Kill()                         // the tracker stopped the pipelines; the finished segments stay for reuse
	keyedSegment(t, c, src, 2, "alex") // the new pipeline serves 2 from the old file, and makes 4 and 5 ahead
	p := pipelineOf(s, false)
	require.NotNil(t, p)
	// Past the cap the oldest go (0 and 1), but 2 and 3, in the new pipeline's window, stay: over
	// the cap rather than removing what is about to play. The accounting drops a segment before
	// its file is removed (outside the budget's lock), so both are waited for, and the new ffmpeg's
	// exit (the caps are checked again then).
	want := []bool{false, false, true, true, true, true}
	require.Eventually(t, func() bool {
		used, _ := c.settings.disk.usage(s)
		return !ffmpegRunning(p) && used == 4000 && equalBools(onDisk(t, c, src.Key), want)
	}, 5*time.Second, 5*time.Millisecond, "segments 2 and 3, in the new pipeline's window, stay: %v", onDisk(t, c, src.Key))
}

// A segment an ffmpeg lists after its session was destroyed (a Destroy that gave up waiting for
// it) isn't accounted again: it would never be freed.
func TestNoAccountingAfterTheSessionIsForgotten(t *testing.T) {
	c := newCappedCassette(t, 1<<30, 1<<30)
	src := remoteSource("session-late-seg", "/media/episode.mkv")
	keyedSegment(t, c, src, 0, "alex")
	waitKeyframesSaved(t, c, src.Hash)
	s := c.lookupSession(src.Key)
	p := pipelineOf(s, false)
	require.Eventually(t, func() bool { used, _ := c.settings.disk.usage(s); return used == 6000 }, 5*time.Second, 5*time.Millisecond)
	path := p.segments.Path(0)
	c.settings.disk.forgetSession(s)
	c.settings.disk.add(p, 0, path) // late
	used, total := c.settings.disk.usage(s)
	require.Zero(t, used)
	require.Zero(t, total)
}

// The local files' transcoder and the playback sessions' converter share one budget: its total
// cap holds across both.
func TestSharedDiskBudget(t *testing.T) {
	budget := NewDiskBudget(1<<30, 9500)
	logger := zerolog.Nop()
	mk := func() *Cassette {
		c, err := New(&NewCassetteOptions{Logger: &logger, HwAccelKind: "cpu", AllowCPUVideoEncoding: true, TempOutDir: t.TempDir(),
			FfmpegPath: sizedFfmpeg(t), FfprobePath: writeScript(t, "ffprobe", sixKeyframes), DiskBudget: budget})
		require.NoError(t, err)
		t.Cleanup(c.Destroy)
		return c
	}
	a, b := mk(), mk()
	sa := remoteSource("shared-a", "/media/a.mkv")
	keyedSegment(t, a, sa, 0, "alex")
	waitKeyframesSaved(t, a, sa.Hash)
	sb := remoteSource("shared-b", "/media/b.mkv")
	keyedSegment(t, b, sb, 0, "sam")
	waitKeyframesSaved(t, b, sb.Hash)
	// As in TestTotalDiskCap: 9000 kept (each converter alone would keep its 6000: 12000).
	require.Eventually(t, func() bool {
		_, total := budget.usage(nil)
		return total == 9000
	}, 5*time.Second, 5*time.Millisecond)
}

// A segment an ffmpeg is at can't be removed while that ffmpeg runs; once it exits, the caps are
// checked again. Before, they were only checked when a segment was listed, so with A's ffmpeg
// still at its last segment while B finished, the total stayed over its cap for good (10000 kept
// here instead of 9000, the extra segment never removed). TestSharedDiskBudget hit this when CI
// happened to run its two ffmpegs in this order.
func TestCapsAreCheckedAgainWhenAnFfmpegExits(t *testing.T) {
	budget := NewDiskBudget(1<<30, 9500)
	logger := zerolog.Nop()
	gate := filepath.Join(t.TempDir(), "exit")
	t.Cleanup(func() { _ = os.WriteFile(gate, nil, 0o600) })
	mk := func(ffmpeg string) *Cassette {
		c, err := New(&NewCassetteOptions{Logger: &logger, HwAccelKind: "cpu", AllowCPUVideoEncoding: true, TempOutDir: t.TempDir(),
			FfmpegPath: ffmpeg, FfprobePath: writeScript(t, "ffprobe", sixKeyframes), DiskBudget: budget})
		require.NoError(t, err)
		t.Cleanup(c.Destroy)
		return c
	}
	// A's ffmpeg writes its six segments, then stays at the last one until the gate opens.
	held := writeScript(t, "ffmpeg", `out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
i=$start
while [ "$i" -lt 6 ]; do
	f=$(printf "$out" "$i"); head -c 1000 /dev/zero > "$f"; echo "${f##*/}"; i=$((i+1))
done
while [ ! -e '`+gate+`' ]; do sleep 0.01; done`)
	a, b := mk(held), mk(sizedFfmpeg(t))
	sa := remoteSource("held-a", "/media/a.mkv")
	keyedSegment(t, a, sa, 0, "alex")
	sessA := a.lookupSession(sa.Key)
	require.NotNil(t, sessA)
	require.Eventually(t, func() bool { used, _ := budget.usage(sessA); return used == 6000 }, 5*time.Second, time.Millisecond)

	sb := remoteSource("held-b", "/media/b.mkv")
	keyedSegment(t, b, sb, 0, "sam")
	sessB := b.lookupSession(sb.Key)
	require.NotNil(t, sessB)
	pb := pipelineOf(sessB, false)
	require.NotNil(t, pb)
	// B's ffmpeg wrote its six segments and exited while A's was still at its last segment, so
	// that one couldn't be removed as B's were listed.
	require.Eventually(t, func() bool { return pb.segments.IsReady(0) && !ffmpegRunning(pb) }, 5*time.Second, time.Millisecond)
	require.NoError(t, os.WriteFile(gate, nil, 0o600))
	require.Eventually(t, func() bool { _, total := budget.usage(nil); return total == 9000 }, 5*time.Second, time.Millisecond)
}

// ffmpegRunning reports whether an ffmpeg of p still runs.
func ffmpegRunning(p *Pipeline) bool {
	p.headsMu.RLock()
	defer p.headsMu.RUnlock()
	for _, h := range p.heads {
		if h.segment != deletedHead().segment {
			return true
		}
	}
	return false
}

// The budget lives as long as the server: it must keep no destroyed session alive (with its
// pipelines, segment tables and keyframes). Before, a set of every forgotten session grew for
// the whole uptime.
func TestTheBudgetKeepsNoForgottenSession(t *testing.T) {
	b := NewDiskBudget(0, 0)
	refs := make([]weak.Pointer[Session], 0, 100)
	for range 100 {
		s := &Session{}
		b.forgetSession(s)
		refs = append(refs, weak.Make(s))
	}
	runtime.GC()
	runtime.GC()
	alive := 0
	for _, r := range refs {
		if r.Value() != nil {
			alive++
		}
	}
	require.Zero(t, alive, "forgotten sessions still referenced by the budget")
	runtime.KeepAlive(b) // the budget itself lives on, as in the server
}
