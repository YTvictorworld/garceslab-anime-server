package cassette

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// stopWhileSpawningWriter is a log destination that, when runHead logs "spawning ffmpeg" (the
// head took its slot and is about to start ffmpeg), holds the pipeline's heads lock so that the
// started ffmpeg can't be registered yet, waits until that ffmpeg is running (its child wrote
// started), then stops the pipeline: the stop can't kill an ffmpeg it doesn't know about, and
// runHead kills it itself once it gets the lock.
type stopWhileSpawningWriter struct {
	pipeline atomic.Pointer[Pipeline]
	started  string
	stopped  atomic.Pointer[<-chan struct{}]
}

func (w *stopWhileSpawningWriter) Write(b []byte) (int, error) {
	if p := w.pipeline.Load(); p != nil && bytes.Contains(b, []byte("spawning ffmpeg")) {
		w.pipeline.Store(nil)
		p.headsMu.Lock()
		go func() {
			for {
				if _, err := os.Stat(w.started); err == nil {
					break
				}
				time.Sleep(time.Millisecond)
			}
			p.cancel() // what Stop does first; then it takes the lock runHead is waiting for
			p.headsMu.Unlock()
			stopped := p.Stop()
			w.stopped.Store(&stopped)
		}()
	}
	return len(b), nil
}

// A pipeline stopped while one of its ffmpeg was starting said it had stopped (Stop's channel
// closed) before that ffmpeg was reaped. The next pipeline of the same quality then started at
// once instead of waiting for it, and the stuck ffmpeg still held its slot of the governor: with
// as many slots as CPUs (4 on CI), the new request then waited for a slot without end, ignoring
// its own deadline (TestStuckEncoderStopBlocksOnlyItsOwnPipeline hung on CI, 1 run in ~100 with
// 4 CPUs). Stop's channel must close only once every ffmpeg the pipeline started has exited.
func TestStopWaitsForAnFfmpegStillStarting(t *testing.T) {
	gate := makeFifo(t)
	started := filepath.Join(t.TempDir(), "started")
	// The ffmpeg leaves a child holding its output until the gate opens: killing it doesn't end
	// Wait (as with a real ffmpeg whose child keeps the pipe).
	ffmpeg := writeScript(t, "ffmpeg", `(: > '`+started+`'; read _ < '`+gate+`') &
read -r _ || true`)
	logs := &stopWhileSpawningWriter{started: started}
	c, p := newSlotTestPipelineWithLogger(t, ffmpeg, zerolog.New(logs).Level(zerolog.TraceLevel))
	c.settings.ffmpegWaitDelay = time.Hour
	gateOpened := false
	t.Cleanup(func() {
		if !gateOpened {
			openGate(t, gate)
		}
	})

	logs.pipeline.Store(p)
	headDone := make(chan error, 1)
	go func() { headDone <- p.runHead(context.Background(), 0) }()
	require.Eventually(t, func() bool { return logs.stopped.Load() != nil }, 5*time.Second, time.Millisecond,
		"the pipeline was not stopped while its ffmpeg was starting")
	stopped := *logs.stopped.Load()

	select {
	case <-stopped:
		t.Fatal("Stop said the pipeline stopped while its ffmpeg was still running")
	case <-time.After(300 * time.Millisecond):
	}

	openGate(t, gate)
	gateOpened = true
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the pipeline never stopped after its ffmpeg exited")
	}
	require.Error(t, <-headDone, "the head of a stopped pipeline must not run")
}

// A request waiting for a free slot of the governor (every slot taken) waited without end: the
// wait used the pipeline's context, not the request's.
func TestSegmentRequestWaitingForAGovernorSlotEndsWithItsContext(t *testing.T) {
	_, p := newSlotTestPipeline(t, segmentFfmpeg(t), nil)

	taken := 0
	for full := false; !full; {
		select {
		case p.governor.sem <- struct{}{}:
			taken++
		default:
			full = true
		}
	}
	t.Cleanup(func() {
		for range taken {
			<-p.governor.sem
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	require.Error(t, answerWithin(t, func() error { _, err := p.GetSegment(ctx, 0); return err }))
}
