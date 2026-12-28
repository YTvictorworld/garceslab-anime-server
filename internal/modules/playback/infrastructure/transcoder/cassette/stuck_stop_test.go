package cassette

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Tests for the second review of #255: an ffmpeg whose stop never ends (a hung disk, or a child
// still holding its stderr) must not let a later pipeline reuse its half-written segment, delete
// a later pipeline's files, or keep the session's other encoders running.

// stuckSession returns a session whose first 480p ffmpeg writes segments 0 and 1, lists them,
// leaves segment 2 half-written and keeps a child holding its stderr until release is called, so
// its stop doesn't end before that (the ffmpeg wait delay is an hour). Every other ffmpeg writes
// and lists two segments and waits to be told to quit. The 480p ffmpeg is running when it returns.
func stuckSession(t *testing.T) (c *Cassette, s *Session, release func()) {
	t.Helper()
	ffprobe := writeScript(t, "ffprobe", `printf '0.000000,K__\n2.000000,K__\n4.000000,K__\n6.000000,K__\n8.000000,K__\n10.000000,K__\n'`)
	gate := makeFifo(t)
	stuck := filepath.Join(t.TempDir(), "stuck-started")
	ffmpeg := writeScript(t, "ffmpeg", `out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
for i in $start $((start+1)); do
	f=$(printf "$out" "$i"); echo complete > "$f"; echo "${f##*/}"
done
case "$out" in *480p*)
	if [ ! -e '`+stuck+`' ]; then
		echo partial > "$(printf "$out" $((start+2)))"
		(read _ < '`+gate+`') &
		: > '`+stuck+`'
	fi ;;
esac
read -r _ || true`)
	c = newTestCassette(t, ffmpeg, ffprobe)
	c.settings.ffmpegWaitDelay = time.Hour
	release = sync.OnceFunc(func() { openGate(t, gate) })
	t.Cleanup(release)

	info := charMediaInfos()[0].info
	_, err := c.GetVideoIndex(context.Background(), testMediaPath, "episodehash", info, P480, "client", "token")
	require.NoError(t, err)
	waitKeyframesSaved(t, c, "episodehash")
	s = c.getSessionByPath(testMediaPath)
	require.NotNil(t, s)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err = s.GetVideoSegment(ctx, P480, 0)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		_, err := os.Stat(stuck)
		return err == nil
	}, 5*time.Second, time.Millisecond, "the first 480p ffmpeg never left its half-written segment")
	return c, s, release
}

// dropVideo drops the session's 480p pipeline (Session.Kill) without waiting for it to stop and
// returns it.
func dropVideo(t *testing.T, s *Session) *Pipeline {
	t.Helper()
	p := pipelineOf(s, false)
	require.NotNil(t, p)
	go s.Kill()
	require.Eventually(t, func() bool { return pipelineOf(s, false) == nil }, 5*time.Second, time.Millisecond)
	return p
}

func waitStopped(t *testing.T, p *Pipeline, what string) {
	t.Helper()
	select {
	case <-p.stopped:
	case <-time.After(10 * time.Second):
		t.Fatal(what)
	}
}

func readSegment(t *testing.T, s *Session, seg int32) (path, content string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	path, err := s.GetVideoSegment(ctx, P480, seg)
	require.NoError(t, err)
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	return path, string(b)
}

// Encoder A is stuck stopping; B (made while A stops) is dropped before it did anything, and C is
// made. C waited only for B, which stopped at once, and took A's half-written segment as ready
// (the same file name: encoder numbers restart at 0 in every pipeline); A's reaper could later
// delete C's files. C must encode that segment itself and keep its files.
func TestOverlappingStopsNeverShareSegmentFiles(t *testing.T) {
	_, s, release := stuckSession(t)
	a := dropVideo(t, s)

	_, err := s.GetVideoIndex(P480, "token")
	require.NoError(t, err)
	b := dropVideo(t, s)
	waitStopped(t, b, "a pipeline that never ran ffmpeg didn't stop")

	path, content := readSegment(t, s, 2)
	require.Equal(t, "complete\n", content, "the player got the stuck encoder's half-written segment")

	release() // A's stop ends now: its reaper must not delete C's files
	waitStopped(t, a, "the stuck encoder never stopped after its child exited")
	require.FileExists(t, path, "the stuck encoder's reaper deleted a later pipeline's segment")
}

// The new pipeline gives up waiting for a stuck stop (previousStopLimit) and encodes on its own.
// The stuck encoder's half-written segment stayed on disk, and the next pipeline of the quality
// (whose previous one stopped cleanly) took it as ready. Nothing the stuck encoder left unfinished
// is ever reused, and its reaper deletes none of the later pipelines' files.
func TestGivingUpOnAStuckStopReusesNothingItLeft(t *testing.T) {
	c, s, release := stuckSession(t)
	c.settings.previousStopLimit = 100 * time.Millisecond
	a := dropVideo(t, s)

	// B gives up waiting for A and encodes segment 4 itself.
	path4, content := readSegment(t, s, 4)
	require.Equal(t, "complete\n", content)

	release()
	waitStopped(t, a, "the stuck encoder never stopped after its child exited")
	require.FileExists(t, path4, "the stuck encoder's reaper deleted a later pipeline's segment")

	// B is dropped and stops cleanly; C must not take A's half-written segment 2 as ready.
	b := pipelineOf(s, false)
	require.NotNil(t, b)
	s.Kill()
	waitStopped(t, b, "a pipeline whose ffmpeg quits on request didn't stop")
	_, content = readSegment(t, s, 2)
	require.Equal(t, "complete\n", content, "the player got the stuck encoder's half-written segment")
}

// Session.Kill stopped its pipelines one after the other, waiting for each: behind a stuck 480p
// stop, the audio encoder was never stopped and its ffmpeg kept running (and its governor slot).
// Every pipeline is told to stop first; a stuck one delays nobody else.
func TestStuckVideoStopStillStopsTheAudio(t *testing.T) {
	_, s, _ := stuckSession(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := s.GetAudioSegment(ctx, 0, 0)
	require.NoError(t, err)
	audio := pipelineOf(s, true)
	require.NotNil(t, audio)

	go s.Kill()
	waitStopped(t, audio, "the audio encoder was never stopped behind the stuck 480p stop")
	require.Error(t, audio.ctx.Err())
}

// Third review of #255: the limit on the wait for a stuck previous encoder was a new timer in
// every request, and each request's own deadline came first, so a player that retries with a
// timeout shorter than the limit (hls.js does) never got the quality back while the old encoder
// was stuck; audio, which never prefetches, never recovered. The limit is one deadline per
// pipeline: once it has passed, a short request succeeds, for video and for audio.
func TestShortRetriesRecoverAfterTheStuckEncoderLimit(t *testing.T) {
	ffprobe := writeScript(t, "ffprobe", `printf '0.000000,K__\n2.000000,K__\n4.000000,K__\n6.000000,K__\n8.000000,K__\n10.000000,K__\n'`)
	gates := map[string]string{"video": makeFifo(t), "audio": makeFifo(t)}
	markers := t.TempDir()
	// The first 480p ffmpeg and the first audio 0 ffmpeg each leave a child holding their stderr
	// until the gate opens; every ffmpeg writes and lists two segments and waits to be told to quit.
	ffmpeg := writeScript(t, "ffmpeg", `out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
for i in $start $((start+1)); do
	f=$(printf "$out" "$i"); echo complete > "$f"; echo "${f##*/}"
done
kind=""
gate=""
case "$out" in
	*480p*) kind=video; gate='`+gates["video"]+`' ;;
	*segment-a0-*) kind=audio; gate='`+gates["audio"]+`' ;;
esac
if [ -n "$kind" ] && [ ! -e '`+markers+`'/$kind ]; then
	(read _ < "$gate") &
	: > '`+markers+`'/$kind
fi
read -r _ || true`)
	c := newTestCassette(t, ffmpeg, ffprobe)
	c.settings.ffmpegWaitDelay = time.Hour
	t.Cleanup(func() {
		openGate(t, gates["video"])
		openGate(t, gates["audio"])
	})
	const limit = 500 * time.Millisecond
	c.settings.previousStopLimit = limit
	info := charMediaInfos()[0].info
	_, err := c.GetVideoIndex(context.Background(), testMediaPath, "episodehash", info, P480, "client", "token")
	require.NoError(t, err)
	waitKeyframesSaved(t, c, "episodehash")
	s := c.getSessionByPath(testMediaPath)
	require.NotNil(t, s)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err = s.GetVideoSegment(ctx, P480, 0)
	require.NoError(t, err)
	_, err = s.GetAudioSegment(ctx, 0, 0)
	require.NoError(t, err)
	for _, kind := range []string{"video", "audio"} {
		require.Eventually(t, func() bool {
			_, err := os.Stat(filepath.Join(markers, kind))
			return err == nil
		}, 5*time.Second, time.Millisecond, "the first %s ffmpeg never started", kind)
	}
	go s.Kill() // never ends while the gate is closed
	require.Eventually(t, func() bool { return pipelineOf(s, false) == nil && pipelineOf(s, true) == nil },
		5*time.Second, time.Millisecond)

	for name, request := range map[string]func(ctx context.Context) error{
		"video": func(ctx context.Context) error { _, err := s.GetVideoSegment(ctx, P480, 4); return err },
		"audio": func(ctx context.Context) error { _, err := s.GetAudioSegment(ctx, 0, 4); return err },
	} {
		// The player retries with a timeout shorter than the limit.
		recovered := false
		for until := time.Now().Add(limit + 5*time.Second); !recovered && time.Now().Before(until); {
			ctx, cancel := context.WithTimeout(context.Background(), limit*3/5)
			recovered = request(ctx) == nil
			cancel()
		}
		require.True(t, recovered, "%s never came back while the old encoder was stuck", name)
	}
}

// Third review of #255: the generation in the file names was unique only within a session, but
// the folder is per file. A new session of the same file (after a failed one was dropped, after
// Destroy gave up waiting, or in a new transcoder) started again at g1 in the same folder, where
// the old session's stuck ffmpeg could still write or its reaper delete the new session's files.
func TestNewSessionOfTheSameFileSharesNoFileWithAStuckOldOne(t *testing.T) {
	c, old, release := stuckSession(t)
	stuck := pipelineOf(old, false)
	require.NotNil(t, stuck)
	// The old session is forgotten and stopped without removing its folder, like a failed one.
	require.True(t, c.sessions.CompareAndDelete(fileKey(testMediaPath), old))
	old.shutdown()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	path, err := c.GetVideoSegment(ctx, testMediaPath, "episodehash", charMediaInfos()[0].info, P480, 2, "client")
	require.NoError(t, err)
	require.NotSame(t, old, c.getSessionByPath(testMediaPath))
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "complete\n", string(b))

	release() // the old session's stuck stop ends: its reaper must not touch the new session's files
	waitStopped(t, stuck, "the stuck encoder never stopped after its child exited")
	require.FileExists(t, path, "the old session's reaper deleted the new session's segment")
}
