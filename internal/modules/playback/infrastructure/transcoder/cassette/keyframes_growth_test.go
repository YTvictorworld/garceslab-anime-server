package cassette

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Regression test (#332): a pipeline sized its segment table from the keyframes known when it was
// made, and only then asked to hear about new ones. Keyframes that arrived in between (here: all
// the rest, the read finishing) never reached the table, which stayed at the first 100 segments
// while the index had 200. A seek then started a head past the table's end, and checking its
// segments panicked with "index out of range [100] with length 100", taking the server down.
func TestSeekWhileTheKeyframesAreStillArrivingDoesNotCrash(t *testing.T) {
	gate := makeFifo(t)
	// The first 100 keyframes (one batch, which releases the requests), then the other 100 once
	// the gate opens.
	ffprobe := writeScript(t, "ffprobe", `i=0; while [ $i -lt 200 ]; do
	if [ $i -eq 100 ]; then read _ < '`+gate+`'; fi
	printf '%d.%d00000,K__\n' $((i/2)) $((i%2*5)); i=$((i+1))
done`)
	c := newTestCassette(t, segmentFfmpeg(t), ffprobe)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	require.NoError(t, getMaster(ctx, c))
	s := c.getSessionByPath(testMediaPath)
	require.NotNil(t, s)
	ki := s.Keyframes
	length, done := ki.Length()
	require.EqualValues(t, 100, length)
	require.False(t, done)

	// The next time anyone reads how many keyframes there are, the rest arrive right after.
	var once sync.Once
	rest := func() {
		once.Do(func() {
			openGate(t, gate)
			deadline := time.Now().Add(5 * time.Second)
			for {
				ki.mu.RLock()
				done := ki.IsDone
				ki.mu.RUnlock()
				if done {
					return
				}
				if time.Now().After(deadline) {
					t.Error("the rest of the keyframes never arrived")
					return
				}
				time.Sleep(time.Millisecond)
			}
		})
	}
	ki.mu.Lock()
	ki.afterLength = rest
	ki.mu.Unlock()

	p, err := s.getVideoPipeline(P480)
	require.NoError(t, err)
	rest() // whoever read the length first, every keyframe is in by now
	waitKeyframesSaved(t, c, "episodehash")

	// The player seeks to segment 60: the head covers up to segment 160.
	_, err = p.GetSegment(ctx, 60)
	require.NoError(t, err)
	require.Equal(t, 200, p.segments.Len(), "the segment table missed keyframes that arrived")
}

// A request for a segment the playlist never listed (past the keyframes known, or negative) is
// answered with an error; it used to panic on the segment table (#332).
func TestSegmentPastTheKeyframesIsAnErrorNotACrash(t *testing.T) {
	p := newSeekTestPipeline(t, segmentFfmpeg(t))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, seg := range []int32{200, 5000, -1} {
		_, err := p.GetSegment(ctx, seg)
		require.Error(t, err, "segment %d", seg)
	}
	require.False(t, p.segments.IsReady(200))
	require.False(t, p.segments.MarkReady(200, 0, "x"))
	require.Error(t, p.segments.WaitFor(ctx, 200, nil))
}
