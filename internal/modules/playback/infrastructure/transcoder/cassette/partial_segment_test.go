package cassette

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Regression test (#255): ffmpeg writes a segment straight to its final name and lists it on
// stdout once it is complete. When the pipeline was stopped (switching files, the idle cleaner)
// while ffmpeg was in the middle of a segment, the half-written file stayed on disk, and the next
// pipeline of the file took every segment file it found as ready: the player got a cut segment.
// Only the segments ffmpeg finished may be reused.
func TestHalfWrittenSegmentOfAKilledEncoderIsNotReused(t *testing.T) {
	ffprobe := writeScript(t, "ffprobe", `printf '0.000000,K__\n2.000000,K__\n4.000000,K__\n6.000000,K__\n8.000000,K__\n10.000000,K__\n'`)
	partialWritten := filepath.Join(t.TempDir(), "partial-written")
	// Like the real one: the first two segments of its range are complete and listed; the third
	// is half-written (not listed) when it is killed.
	ffmpeg := writeScript(t, "ffmpeg", `out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
for i in $start $((start+1)); do
	f=$(printf "$out" "$i"); echo complete > "$f"; echo "${f##*/}"
done
echo partial > "$(printf "$out" $((start+2)))"
: > '`+partialWritten+`'
read -r _ || true`)
	c := newTestCassette(t, ffmpeg, ffprobe)
	info := charMediaInfos()[0].info
	segment := func(seg int32) string {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		path, err := c.GetVideoSegment(ctx, testMediaPath, "episodehash", info, P480, seg, "client")
		require.NoError(t, err)
		return path
	}

	require.NotEmpty(t, segment(0))
	waitKeyframesSaved(t, c, "episodehash")
	require.Eventually(t, func() bool {
		_, err := os.Stat(partialWritten)
		return err == nil
	}, 5*time.Second, time.Millisecond, "ffmpeg never started its third segment")

	// The pipeline is stopped while ffmpeg is in the middle of segment 2, once the server has
	// read ffmpeg's line for segment 1 (#326): the marker file above only says ffmpeg wrote
	// that line, and a stop that lands before the server reads it rightly drops it.
	s := c.getSessionByPath(testMediaPath)
	require.NotNil(t, s)
	first := pipelineOf(s, false)
	require.NotNil(t, first)
	require.Eventually(t, func() bool {
		_, finished := s.finishedSegments(first.reuseKey)[1]
		return first.segments.IsReady(1) && finished
	}, 5*time.Second, time.Millisecond, "segment 1 was never marked ready")
	s.Kill()

	// The next pipeline of the file reuses the finished segments, not the half-written one.
	_, err := s.GetVideoIndex(P480, "token")
	require.NoError(t, err)
	p := pipelineOf(s, false)
	require.NotNil(t, p)
	require.True(t, p.segments.IsReady(0), "a finished segment was not reused")
	require.True(t, p.segments.IsReady(1), "a finished segment was not reused")
	require.False(t, p.segments.IsReady(2), "the half-written segment was taken as ready")

	// Asking for it encodes it again.
	b, err := os.ReadFile(segment(2))
	require.NoError(t, err)
	require.Equal(t, "complete\n", string(b), "the player got a half-written segment")
}

// Same bug, while the old encoder is still being stopped (#255): a pipeline is dropped from its
// session first and its ffmpeg stopped after. A request in between made a new pipeline, which
// looked for reusable segments before the old ffmpeg's half-written one was removed. The new
// pipeline reuses only the segments ffmpeg listed as finished, whenever the old one stops.
func TestNewPipelineDoesNotReuseAStoppingEncodersUnfinishedSegment(t *testing.T) {
	ffprobe := writeScript(t, "ffprobe", `printf '0.000000,K__\n2.000000,K__\n4.000000,K__\n6.000000,K__\n8.000000,K__\n10.000000,K__\n'`)
	gate := makeFifo(t)
	partialWritten := filepath.Join(t.TempDir(), "partial-written")
	// The first ffmpeg leaves a child holding its stderr until the test opens the gate, so its
	// stop (Wait) doesn't end before that; later ones only write and list two segments.
	ffmpeg := writeScript(t, "ffmpeg", `out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
for i in $start $((start+1)); do
	f=$(printf "$out" "$i"); echo complete > "$f"; echo "${f##*/}"
done
if [ ! -e '`+partialWritten+`' ]; then
	echo partial > "$(printf "$out" $((start+2)))"
	(read _ < '`+gate+`') &
	: > '`+partialWritten+`'
fi
read -r _ || true`)
	c := newTestCassette(t, ffmpeg, ffprobe)
	info := charMediaInfos()[0].info
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := c.GetVideoSegment(ctx, testMediaPath, "episodehash", info, P480, 0, "client")
	require.NoError(t, err)
	waitKeyframesSaved(t, c, "episodehash")
	require.Eventually(t, func() bool {
		_, err := os.Stat(partialWritten)
		return err == nil
	}, 5*time.Second, time.Millisecond, "ffmpeg never started its third segment")

	// The pipeline is stopped once the server has read ffmpeg's line for segment 1, as in the
	// test above (#326, #332): the marker file only says ffmpeg wrote that line, and a stop that
	// lands before the server reads it rightly drops the segment.
	s := c.getSessionByPath(testMediaPath)
	require.NotNil(t, s)
	first := pipelineOf(s, false)
	require.NotNil(t, first)
	require.Eventually(t, func() bool {
		_, finished := s.finishedSegments(first.reuseKey)[1]
		return first.segments.IsReady(1) && finished
	}, 5*time.Second, time.Millisecond, "segment 1 was never marked ready")
	killed := make(chan struct{})
	go func() { defer close(killed); s.Kill() }()
	require.Eventually(t, func() bool { return pipelineOf(s, false) == nil }, 5*time.Second, time.Millisecond,
		"the pipeline was never dropped")

	// A request makes a new pipeline while the old ffmpeg is still being stopped.
	_, err = s.GetVideoIndex(P480, "token")
	require.NoError(t, err)
	p := pipelineOf(s, false)
	require.NotNil(t, p)

	openGate(t, gate) // the old ffmpeg's stop ends now
	<-killed
	require.True(t, p.segments.IsReady(0), "a finished segment was not reused")
	require.True(t, p.segments.IsReady(1), "a finished segment was not reused")
	require.False(t, p.segments.IsReady(2), "the half-written segment was taken as ready")

	path, err := s.GetVideoSegment(ctx, P480, 2)
	require.NoError(t, err)
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "complete\n", string(b), "the player got a half-written segment")
}

// Review of #255: a stopped ffmpeg whose stop never ends (a hung disk, or a child still holding
// its stderr) made every new pipeline of the session wait for it with no limit: audio requests
// blocked forever and video requests leaked goroutines. Only the pipeline that writes the same
// files waits for it, and that wait ends with the request.
func TestStuckEncoderStopBlocksOnlyItsOwnPipeline(t *testing.T) {
	ffprobe := writeScript(t, "ffprobe", `printf '0.000000,K__\n2.000000,K__\n4.000000,K__\n6.000000,K__\n8.000000,K__\n10.000000,K__\n'`)
	gate := makeFifo(t)
	stuckStarted := filepath.Join(t.TempDir(), "stuck-started")
	// The first ffmpeg leaves a child holding its stderr until the test opens the gate (at the
	// end), so its stop doesn't end on its own; later ones write and list two segments.
	ffmpeg := writeScript(t, "ffmpeg", `out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
if [ ! -e '`+stuckStarted+`' ]; then
	(read _ < '`+gate+`') &
	: > '`+stuckStarted+`'
	read -r _ || true
	exit 0
fi
for i in $start $((start+1)); do
	f=$(printf "$out" "$i"); echo complete > "$f"; echo "${f##*/}"
done
read -r _ || true`)
	c := newTestCassette(t, ffmpeg, ffprobe)
	c.settings.ffmpegWaitDelay = time.Hour // the stuck stop really never ends during the test
	t.Cleanup(func() { openGate(t, gate) })
	info := charMediaInfos()[0].info
	_, err := c.GetVideoIndex(context.Background(), testMediaPath, "episodehash", info, P480, "client", "token")
	require.NoError(t, err)
	waitKeyframesSaved(t, c, "episodehash")
	s := c.getSessionByPath(testMediaPath)
	require.NotNil(t, s)

	// The 480p encoder starts the stuck ffmpeg, then its session is stopped (a file switch).
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = s.GetVideoSegment(ctx, P480, 0)
	}()
	require.Eventually(t, func() bool {
		_, err := os.Stat(stuckStarted)
		return err == nil
	}, 5*time.Second, time.Millisecond, "the first ffmpeg never started")
	go s.Kill() // never returns while the gate is closed
	require.Eventually(t, func() bool { return pipelineOf(s, false) == nil }, 5*time.Second, time.Millisecond)

	// Other qualities and audio tracks don't write those files: they work at once.
	for name, request := range map[string]func(ctx context.Context) error{
		"720p video": func(ctx context.Context) error { _, err := s.GetVideoSegment(ctx, P720, 0); return err },
		"audio 0":    func(ctx context.Context) error { _, err := s.GetAudioSegment(ctx, 0, 0); return err },
		"audio 1":    func(ctx context.Context) error { _, err := s.GetAudioSegment(ctx, 1, 0); return err },
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		require.NoError(t, answerWithin(t, func() error { return request(ctx) }), name)
		cancel()
	}

	// A new 480p request waits for the stuck stop, but no longer than its own context.
	for name, request := range map[string]func(ctx context.Context) error{
		"480p video": func(ctx context.Context) error { _, err := s.GetVideoSegment(ctx, P480, 2); return err },
		"480p video, without the session's own wrapper": func(ctx context.Context) error {
			p, err := s.getVideoPipeline(P480)
			if err != nil {
				return err
			}
			_, err = p.GetSegment(ctx, 2)
			return err
		},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		require.Error(t, answerWithin(t, func() error { return request(ctx) }), name)
		cancel()
	}
}

// Review of #255 (pre-existing): a head told to quit (its context cancelled: a seek far away
// cancels a head that has no process yet, or the pipeline stops) has ffmpeg sent "q", and ffmpeg
// then closes the segment it is writing early and lists it like any other. That cut segment was
// marked ready and recorded as finished. A segment listed after the head was told to quit is not
// trusted.
func TestSegmentCutShortByQuitIsNotTrusted(t *testing.T) {
	ffprobe := writeScript(t, "ffprobe", `printf '0.000000,K__\n2.000000,K__\n4.000000,K__\n6.000000,K__\n8.000000,K__\n10.000000,K__\n'`)
	started := filepath.Join(t.TempDir(), "started")
	// Like ffmpeg on "q": it closes the segment it is writing (cut short) and lists it.
	ffmpeg := writeScript(t, "ffmpeg", `out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
: > '`+started+`'
read -r _ || true
f=$(printf "$out" "$start"); echo cut > "$f"; echo "${f##*/}"`)
	c := newTestCassette(t, ffmpeg, ffprobe)
	info := charMediaInfos()[0].info
	_, err := c.GetVideoIndex(context.Background(), testMediaPath, "episodehash", info, P480, "client", "token")
	require.NoError(t, err)
	waitKeyframesSaved(t, c, "episodehash")
	s := c.getSessionByPath(testMediaPath)
	require.NotNil(t, s)
	p := pipelineOf(s, false)
	require.NotNil(t, p)

	require.NoError(t, p.runHead(context.Background(), 0))
	require.Eventually(t, func() bool {
		_, err := os.Stat(started)
		return err == nil
	}, 5*time.Second, time.Millisecond, "ffmpeg never started")
	// The head is told to quit, as a seek far away does to a head that has no process yet.
	p.headsMu.Lock()
	p.heads[0].cancel()
	p.headsMu.Unlock()
	require.Eventually(t, func() bool {
		p.headsMu.RLock()
		defer p.headsMu.RUnlock()
		return p.heads[0].segment == -1
	}, 5*time.Second, time.Millisecond, "the head was never reaped")

	require.False(t, p.segments.IsReady(0), "a segment cut short by \"q\" was served as ready")
	require.Empty(t, s.finishedSegments(p.reuseKey), "a segment cut short by \"q\" was recorded as finished")
}
