package cassette

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Tests for #262: the request that seeks far away kills the distant heads, and that kill closed
// the channel the request itself was about to wait on, so it failed at once and the player had
// to ask for the segment again.

// newSeekTestPipeline returns the 480p pipeline of a file with 200 keyframes half a second apart.
func newSeekTestPipeline(t *testing.T, ffmpeg string) *Pipeline {
	t.Helper()
	c := newTestCassette(t, ffmpeg, writeScript(t, "ffprobe",
		`i=0; while [ $i -lt 200 ]; do printf '%d.%d00000,K__\n' $((i/2)) $((i%2*5)); i=$((i+1)); done`))
	info := charMediaInfos()[0].info
	_, err := c.GetVideoIndex(context.Background(), testMediaPath, "episodehash", info, P480, "client", "token")
	require.NoError(t, err)
	waitKeyframesSaved(t, c, "episodehash")
	s := c.getSessionByPath(testMediaPath)
	require.NotNil(t, s)
	p, err := s.getVideoPipeline(P480)
	require.NoError(t, err)
	length, done := s.Keyframes.Length()
	require.True(t, done)
	require.EqualValues(t, 200, length)
	return p
}

// readWithin reads the fifo (it blocks until the fake ffmpeg opens it), failing after a while.
func readWithin(t *testing.T, fifo, what string) {
	t.Helper()
	read := make(chan struct{})
	go func() {
		_, _ = os.ReadFile(fifo)
		close(read)
	}()
	select {
	case <-read:
	case <-time.After(10 * time.Second):
		t.Fatal(what)
	}
}

// The player plays from the start, then seeks to segment 150. The request for 150 kills the head
// at the start and starts one at 150; it must wait for that head's segment, not fail.
func TestFarSeekRequestWaitsForItsNewHead(t *testing.T) {
	started, gate := makeFifo(t), makeFifo(t)
	// The head at the start writes and lists two segments right away. Any other head says it
	// started, then writes its two segments only once the gate opens: the seeking request is then
	// waiting for its segment, and before the fix it had already failed.
	ffmpeg := writeScript(t, "ffmpeg", `out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
if [ "$start" -ne 0 ]; then
	echo started > '`+started+`'
	read _ < '`+gate+`'
fi
for i in $start $((start+1)); do
	f=$(printf "$out" "$i"); : > "$f"; echo "${f##*/}"
done
read -r _ || true`)
	p := newSeekTestPipeline(t, ffmpeg)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := p.GetSegment(ctx, 0)
	require.NoError(t, err)
	before := p.killSignal() // a request already waiting on the head at the start

	result := make(chan error, 1)
	go func() {
		_, err := p.GetSegment(ctx, 150)
		result <- err
	}()
	readWithin(t, started, "the seek never started a head at segment 150")
	openGate(t, gate)

	select {
	case err := <-result:
		require.NoError(t, err, "the request that sought failed with the kill of the old head")
	case <-time.After(10 * time.Second):
		t.Fatal("the request that sought never got its segment")
	}
	select {
	case <-before:
	default:
		t.Fatal("the requests waiting on the killed head were not told to stop waiting")
	}
}

// A seek cancels a head whose ffmpeg is still starting and that covers the segment sought. The
// slot stayed, so the request that sought took the segment as covered by it and waited for a
// head that never came (30 s) instead of starting its own.
func TestFarSeekPastAStartingHeadStartsItsOwn(t *testing.T) {
	p := newSeekTestPipeline(t, segmentFfmpeg(t))

	// A head for [0, 100) whose ffmpeg is starting (no process yet), and a request for 0 before.
	p.headsMu.Lock()
	p.heads = append(p.heads, head{segment: 0, end: 100, cancel: func() {}})
	p.headsMu.Unlock()
	p.velocity.Record(0)

	// 60 is 30 s past that head: close enough that the request doesn't start a head of its own
	// while the range is covered, far enough (60 segments) to be a seek.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := p.GetSegment(ctx, 60)
	require.NoError(t, err, "the request waited for a cancelled head instead of starting its own")
}
