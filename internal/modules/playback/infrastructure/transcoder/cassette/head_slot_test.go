package cassette

import (
	"bytes"
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// Tests for the final review of #259: a head that never got its ffmpeg running must free its
// slot in the pipeline. A slot left as {segment, end, cmd: nil} looks like an encoder working on
// that range, so requests for those segments never start ffmpeg and fail after 30 s.

// seekCancelWriter is a log destination that, when runHead logs "spawning ffmpeg" (after the head
// took its slot, before its ffmpeg is registered), cancels every head without a process, as a
// seek far away (killDistantHeads) does at that moment.
type seekCancelWriter struct {
	pipeline atomic.Pointer[Pipeline]
	hit      atomic.Bool
}

func (w *seekCancelWriter) Write(b []byte) (int, error) {
	p := w.pipeline.Load()
	if p != nil && bytes.Contains(b, []byte("spawning ffmpeg")) {
		p.headsMu.Lock()
		for i, h := range p.heads {
			if h.segment >= 0 && h.cmd == nil {
				p.killHeadLocked(i)
				w.hit.Store(true)
			}
		}
		p.headsMu.Unlock()
	}
	return len(b), nil
}

func newSlotTestPipeline(t *testing.T, ffmpeg string, logs *seekCancelWriter) (*Cassette, *Pipeline) {
	t.Helper()
	logger := zerolog.Nop()
	if logs != nil {
		logger = zerolog.New(logs).Level(zerolog.TraceLevel)
	}
	return newSlotTestPipelineWithLogger(t, ffmpeg, logger)
}

func newSlotTestPipelineWithLogger(t *testing.T, ffmpeg string, logger zerolog.Logger) (*Cassette, *Pipeline) {
	t.Helper()
	ffprobe := writeScript(t, "ffprobe", `printf '0.000000,K__\n2.000000,K__\n4.000000,K__\n6.000000,K__\n8.000000,K__\n10.000000,K__\n'`)
	c, err := New(&NewCassetteOptions{
		Logger:      &logger,
		HwAccelKind: "cpu", AllowCPUVideoEncoding: true,
		TempOutDir:  t.TempDir(),
		FfmpegPath:  ffmpeg,
		FfprobePath: ffprobe,
	})
	require.NoError(t, err)
	t.Cleanup(c.Destroy)
	info := charMediaInfos()[0].info
	_, err = c.GetVideoIndex(context.Background(), testMediaPath, "episodehash", info, P480, "client", "token")
	require.NoError(t, err)
	waitKeyframesSaved(t, c, "episodehash")
	s := c.getSessionByPath(testMediaPath)
	require.NotNil(t, s)
	p, err := s.getVideoPipeline(P480)
	require.NoError(t, err)
	return c, p
}

func requireSegmentServed(t *testing.T, p *Pipeline, seg int32) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := p.GetSegment(ctx, seg)
	require.NoError(t, err, "segment %d never served: a dead head's slot blocks it", seg)
}

// A seek far away cancels a head while its ffmpeg is starting. The head kills that ffmpeg (#255)
// but kept its slot, so going back to those segments never started an encoder again.
func TestHeadCancelledWhileStartingFreesItsSlot(t *testing.T) {
	logs := &seekCancelWriter{}
	_, p := newSlotTestPipeline(t, segmentFfmpeg(t), logs)

	logs.pipeline.Store(p)
	require.Error(t, p.runHead(context.Background(), 0), "the cancelled head started anyway")
	logs.pipeline.Store(nil)
	require.True(t, logs.hit.Load(), "the head was not cancelled while starting")

	requireSegmentServed(t, p, 0)
}

// Same orphan slot when ffmpeg can't start at all (or its folder or pipes can't be made): a
// later request for the same range must start a new encoder, not wait for one that never ran.
func TestHeadWhoseFfmpegCantStartFreesItsSlot(t *testing.T) {
	c, p := newSlotTestPipeline(t, "/nonexistent/ffmpeg", nil)

	require.Error(t, p.runHead(context.Background(), 0))

	c.settings.FfmpegPath = segmentFfmpeg(t) // ffmpeg works again (it was being updated)
	requireSegmentServed(t, p, 0)
}
