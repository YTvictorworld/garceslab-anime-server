package cassette

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"seanime/internal/testutil/leakcheck"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// Regression tests (#336): a panic in one of the transcoder's background goroutines took the whole
// server down (net/http only recovers the handler's own goroutine). Each test makes one of them
// panic through a test hook and checks that the process survives, the request waiting on it gets
// an error promptly, the operation is left in a clean failed state (the next request works) and
// no goroutine is left behind.

// promptly bounds how long a request may take to answer after the panic: well under the 30 s a
// segment wait lasts and the 10 s of the tests' own contexts.
const promptly = 5 * time.Second

// panicOnce returns a hook that panics the first time it runs and counts its calls.
func panicOnce(calls *atomic.Int32) func() {
	return func() {
		if calls.Add(1) == 1 {
			panic("test: injected panic")
		}
	}
}

// newPanicTestCassette builds a cassette with the fake ffmpeg and ffprobe of these tests (six
// keyframes, two segments written per head), lets hooks set its test hooks, and returns it with
// the goroutine count before it was made. The caller destroys it before checking for leaks.
func newPanicTestCassette(t *testing.T, hooks func(h *testHooks)) (c *Cassette, baseline int) {
	t.Helper()
	ffmpeg := segmentFfmpeg(t)
	ffprobe := writeScript(t, "ffprobe", `printf '0.000000,K__\n2.000000,K__\n4.000000,K__\n6.000000,K__\n8.000000,K__\n10.000000,K__\n'`)
	baseline = leakcheck.Baseline(t)
	logger := zerolog.Nop()
	c, err := New(&NewCassetteOptions{
		Logger:      &logger,
		HwAccelKind: "cpu", AllowCPUVideoEncoding: true,
		TempOutDir:  t.TempDir(),
		FfmpegPath:  ffmpeg,
		FfprobePath: ffprobe,
	})
	require.NoError(t, err)
	t.Cleanup(c.Destroy) // a no-op once the test destroyed it
	// Set before the first request: the goroutines that read them start after this.
	hooks(&c.settings.hooks)
	return c, baseline
}

// timed runs f and fails the test if it takes longer than promptly.
func timed(t *testing.T, what string, f func() error) error {
	t.Helper()
	start := time.Now()
	err := f()
	require.Less(t, time.Since(start), promptly, "%s took too long: a waiter was left hanging", what)
	return err
}

func videoSegment(c *Cassette, seg int32) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := c.GetVideoSegment(ctx, testMediaPath, "episodehash", charMediaInfos()[0].info, P480, seg, "client")
	return err
}

func master(c *Cassette) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return getMaster(ctx, c)
}

// destroyWithoutLeaks destroys the cassette and checks every goroutine it started has ended.
func destroyWithoutLeaks(t *testing.T, c *Cassette, baseline int) {
	t.Helper()
	c.Destroy()
	leakcheck.Goroutines(t, baseline)
}

// The worker of a video segment request panics: the request got no answer and waited until its
// context ended (the player's timeout), if the server was still up at all.
func TestPanicPreparingAVideoSegmentAnswersAnError(t *testing.T) {
	var calls atomic.Int32
	c, baseline := newPanicTestCassette(t, func(h *testHooks) { h.videoSegment = panicOnce(&calls) })

	err := timed(t, "the segment request", func() error { return videoSegment(c, 0) })
	require.ErrorContains(t, err, "unexpected error")
	// Nothing was left half-done: the same segment is served on the next request.
	require.NoError(t, timed(t, "the next segment request", func() error { return videoSegment(c, 0) }))

	waitKeyframesSaved(t, c, "episodehash")
	destroyWithoutLeaks(t, c, baseline)
}

// The keyframe extraction panics: its waiters must get an error (not wait forever), and the failed
// index must not stay cached, so the next request reads the keyframes again.
func TestPanicReadingTheKeyframesFailsTheRequest(t *testing.T) {
	var calls atomic.Int32
	c, baseline := newPanicTestCassette(t, func(h *testHooks) { h.extraction = panicOnce(&calls) })

	err := timed(t, "the request", func() error { return master(c) })
	require.ErrorContains(t, err, "failed to read the keyframes")
	require.NoError(t, timed(t, "the next request", func() error { return master(c) }))
	require.EqualValues(t, 2, calls.Load(), "the keyframes were not read again")

	waitKeyframesSaved(t, c, "episodehash")
	destroyWithoutLeaks(t, c, baseline)
}

// The session's wait for its keyframes panics: the session must fail (its ready channel closed
// with an error), and the next request must start a new one.
func TestPanicStartingASessionFailsTheRequest(t *testing.T) {
	var calls atomic.Int32
	c, baseline := newPanicTestCassette(t, func(h *testHooks) { h.sessionInit = panicOnce(&calls) })

	err := timed(t, "the request", func() error { return master(c) })
	require.ErrorContains(t, err, "unexpected error")
	require.NoError(t, timed(t, "the next request", func() error { return master(c) }))

	waitKeyframesSaved(t, c, "episodehash")
	destroyWithoutLeaks(t, c, baseline)
}

// A speculative head (prefetch) panics once it holds its slots: it must give back the governor
// slot and its place in the pipeline, or the segments of its range would never be encoded and the
// pipeline would never stop.
func TestPanicInAPrefetchedHeadFreesItsSlots(t *testing.T) {
	var calls atomic.Int32
	panicked := make(chan struct{})
	c, baseline := newPanicTestCassette(t, func(h *testHooks) {
		h.headStarting = func(start int32) {
			if start == 1 && calls.Add(1) == 1 {
				close(panicked)
				panic("test: injected panic")
			}
		}
	})
	require.NoError(t, master(c))
	waitKeyframesSaved(t, c, "episodehash")
	s := c.getSessionByPath(testMediaPath)
	require.NotNil(t, s)
	p, err := s.getVideoPipeline(P480)
	require.NoError(t, err)

	p.prefetch(0) // no head yet: it starts one from segment 1, which panics
	select {
	case <-panicked:
	case <-time.After(promptly):
		t.Fatal("prefetch started no head")
	}
	require.Eventually(t, func() bool {
		return c.GovernorStats().ActiveProcesses == 0 && !headsInUse(p)
	}, promptly, time.Millisecond, "the panicked head kept its governor slot or its place")

	requireSegmentServed(t, p, 1)
	select {
	case <-p.Stop():
	case <-time.After(promptly):
		t.Fatal("the pipeline never stopped: the panicked head is still counted as running")
	}
	destroyWithoutLeaks(t, c, baseline)
}

// headsInUse reports whether any head of p still holds its place.
func headsInUse(p *Pipeline) bool {
	p.headsMu.RLock()
	defer p.headsMu.RUnlock()
	for _, h := range p.heads {
		if h.segment != -1 {
			return true
		}
	}
	return false
}

// Reading ffmpeg's list of finished segments panics: the head must stop and the request waiting
// for its segment must fail now (not after 30 s), and the next request must start a new head.
func TestPanicReadingTheSegmentListFailsTheWaitingRequest(t *testing.T) {
	var calls atomic.Int32
	c, baseline := newPanicTestCassette(t, func(h *testHooks) { h.segmentListed = panicOnce(&calls) })

	err := timed(t, "the segment request", func() error { return videoSegment(c, 0) })
	require.ErrorContains(t, err, "not ready")
	require.NoError(t, timed(t, "the next segment request", func() error { return videoSegment(c, 0) }))

	destroyWithoutLeaks(t, c, baseline)
}

// The goroutine that reaps an ffmpeg panics: ffmpeg must still be reaped and the head's slots
// freed, or the pipeline would never stop (Destroy would wait for it until its limit).
func TestPanicReapingAnEncoderStillFreesIt(t *testing.T) {
	var calls atomic.Int32
	c, baseline := newPanicTestCassette(t, func(h *testHooks) { h.reap = panicOnce(&calls) })

	// The segment may be listed before the reaper panics, or not: either way the request answers
	// promptly.
	_ = timed(t, "the segment request", func() error { return videoSegment(c, 0) })
	require.Eventually(t, func() bool { return calls.Load() >= 1 }, promptly, time.Millisecond)
	require.NoError(t, timed(t, "the next segment request", func() error { return videoSegment(c, 0) }))

	s := c.getSessionByPath(testMediaPath)
	require.NotNil(t, s)
	p, err := s.getVideoPipeline(P480)
	require.NoError(t, err)
	select {
	case <-p.Stop():
	case <-time.After(promptly):
		t.Fatal("the pipeline never stopped: the panicked reaper left its head counted as running")
	}
	require.Eventually(t, func() bool { return c.GovernorStats().ActiveProcesses == 0 }, promptly, time.Millisecond,
		"the panicked reaper kept its governor slot")
	destroyWithoutLeaks(t, c, baseline)
}

// The client tracker panics on an update: it must go on with the next ones (a dead tracker never
// reaps an idle session or encoder again).
func TestPanicInTheClientTrackerKeepsItRunning(t *testing.T) {
	var calls atomic.Int32
	c, baseline := newPanicTestCassette(t, func(h *testHooks) { h.clientUpdate = panicOnce(&calls) })

	require.NoError(t, master(c)) // sends a client update: the tracker panics on it
	require.Eventually(t, func() bool { return calls.Load() == 1 }, promptly, time.Millisecond)
	require.NoError(t, master(c)) // the next update is still handled
	require.Eventually(t, func() bool { return calls.Load() == 2 }, promptly, time.Millisecond,
		"the tracker stopped after the panic")

	waitKeyframesSaved(t, c, "episodehash")
	destroyWithoutLeaks(t, c, baseline)
}

// A finished or failed keyframe index gets no keyframe any more: it must not keep its listeners
// (they hold their pipelines' segment tables), nor take new ones.
func TestFinishedKeyframeIndexKeepsNoListeners(t *testing.T) {
	listeners := func(ki *KeyframeIndex) int {
		ki.mu.RLock()
		defer ki.mu.RUnlock()
		return len(ki.listeners)
	}
	noop := func([]float64) {}

	done := &KeyframeIndex{}
	done.Follow(noop)
	require.Equal(t, 1, listeners(done))
	done.markDone(false)
	require.Zero(t, listeners(done), "a complete index kept its listeners")

	failed := &KeyframeIndex{}
	failed.Follow(noop)
	failed.fail(errPanicked("testing"))
	require.Zero(t, listeners(failed), "a failed index kept its listeners")
	failed.Follow(noop)
	require.Zero(t, listeners(failed), "a failed index took a new listener")
}

// Review of #336: keyframes read from the disk cache are complete, so a panic right after reading
// them (before the waiters were released) skipped the failure path and released nobody: the
// request waited until its timeout. The waiters must be released with the complete index.
func TestPanicAfterReadingCachedKeyframesStillAnswers(t *testing.T) {
	var calls atomic.Int32
	c, baseline := newPanicTestCassette(t, func(h *testHooks) { h.diskCacheHit = panicOnce(&calls) })
	saved := filepath.Join(c.settings.StreamDir, "episodehash", "keyframes.json")
	require.NoError(t, saveInfo(saved, &savedKeyframes{Sha: "episodehash", Keyframes: []float64{0, 2, 4}, IsDone: true}))

	require.NoError(t, timed(t, "the request", func() error { return master(c) }))
	require.EqualValues(t, 1, calls.Load(), "the keyframes were not read from the disk cache")

	destroyWithoutLeaks(t, c, baseline)
}
