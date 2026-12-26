package cassette

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// Tests for #251: a keyframe extraction (ffprobe) that fails, hangs or outlives its transcoder.
// They run small shell scripts in place of ffprobe and order the steps with files, a named pipe
// and channels, never sleeps.

const testMediaPath = "/media/episode.mkv"

// makeFifo creates a named pipe: a fake ffprobe that reads it waits until the test writes to it.
func makeFifo(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "gate")
	if err := exec.Command("mkfifo", p).Run(); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	return p
}

// openGate lets a fake ffprobe blocked on the fifo go on (the write waits for it to open the pipe).
func openGate(t *testing.T, fifo string) {
	t.Helper()
	require.NoError(t, os.WriteFile(fifo, []byte("go\n"), 0o600))
}

// countingFfprobe writes a fake ffprobe that runs firstRun the first time it is started and
// prints the given keyframes (complete, exit 0) every later time.
func countingFfprobe(t *testing.T, firstRun string, keyframes ...float64) string {
	t.Helper()
	count := filepath.Join(t.TempDir(), "runs")
	var ok strings.Builder
	for _, k := range keyframes {
		ok.WriteString(strconv.FormatFloat(k, 'f', 6, 64) + ",K__\\n")
	}
	return writeScript(t, "ffprobe", `n=$(cat '`+count+`' 2>/dev/null || echo 0); n=$((n+1)); echo $n > '`+count+`'
if [ "$n" -eq 1 ]; then
`+firstRun+`
fi
printf '`+ok.String()+`'`)
}

// keyframesPrinted returns shell code printing n keyframes, 2 s apart.
func keyframesPrinted(n int) string {
	return `i=0; while [ $i -lt ` + strconv.Itoa(n) + ` ]; do printf '%d.000000,K__\n' $((i*2)); i=$((i+1)); done`
}

func getMaster(ctx context.Context, c *Cassette) error {
	_, err := c.GetMaster(ctx, testMediaPath, "episodehash", charMediaInfos()[0].info, "client", "token")
	return err
}

// answerWithin runs a request and fails the test if it hasn't answered after a few seconds (the
// bug: it waited forever).
func answerWithin(t *testing.T, request func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- request() }()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("transcode request still waiting for the keyframes: it would never answer")
		return nil
	}
}

// Regression test (#251): when ffprobe died mid-file, its exit error was discarded, so the keyframes
// read until then were marked complete and saved to keyframes.json: the playlist ended early. The
// request must get the error, nothing is saved, and the next request runs ffprobe again (the failed
// index is evicted) and gets the whole index.
func TestFfprobeFailingMidFileIsRetriedNotSavedAsComplete(t *testing.T) {
	ffprobe := countingFfprobe(t,
		`printf '0.000000,K__\n2.000000,K__\n4.000000,K__\n'; echo 'read error at 6 s' >&2; exit 1`,
		0, 2, 4, 6, 8)
	c := newTestCassette(t, "/nonexistent/ffmpeg", ffprobe)

	err := answerWithin(t, func() error { return getMaster(context.Background(), c) })
	require.ErrorContains(t, err, "failed to read the keyframes")
	require.ErrorContains(t, err, "read error at 6 s")
	require.NoFileExists(t, filepath.Join(c.settings.StreamDir, "episodehash", "keyframes.json"),
		"a truncated keyframe index was saved")

	// The failed index was evicted: this request runs ffprobe again, which now works.
	require.NoError(t, answerWithin(t, func() error { return getMaster(context.Background(), c) }))
	waitKeyframesSaved(t, c, "episodehash")
	s := c.getSessionByPath(testMediaPath)
	require.NotNil(t, s)
	length, done := s.Keyframes.Length()
	require.True(t, done)
	require.Equal(t, []float64{0, 2, 4, 6, 8}, s.Keyframes.Slice(0, length))
}

// Regression test (#265): a failed extraction woke its waiters before it removed the failed index
// from the cache, so a request asking again at once (a player's retry) could find it still cached
// and get the same error instead of a new read. The extraction is held right after it woke the
// waiters while the woken request asks again.
func TestRetryRightAfterAFailedKeyframeReadReadsAgain(t *testing.T) {
	ffprobe := countingFfprobe(t, `echo 'read error at 0 s' >&2; exit 1`, 0, 2, 4, 6, 8)
	c := newTestCassette(t, "/nonexistent/ffmpeg", ffprobe)
	held, resume := make(chan struct{}), make(chan struct{})
	c.keyframes.afterFailure = func() {
		close(held)
		<-resume
	}
	defer func() {
		select {
		case <-resume:
		default:
			close(resume)
		}
	}()

	err := answerWithin(t, func() error { return getMaster(context.Background(), c) })
	require.ErrorContains(t, err, "read error at 0 s")
	<-held // the waiters are awake, the extraction hasn't returned yet
	c.keyframes.afterFailure = nil
	require.NoError(t, answerWithin(t, func() error { return getMaster(context.Background(), c) }),
		"the retry got the failed read's error from the cache")
	close(resume)
	waitKeyframesSaved(t, c, "episodehash")
}

// Regression test (#251): when ffprobe failed after the first keyframes (the requests were already
// released), the incomplete index stayed cached as not done: the player got an open playlist that
// never grew and its segments timed out with no clear error. Now the session answers the error and
// the next request starts over with a new extraction.
func TestFfprobeFailingAfterTheFirstKeyframesAnswersAnError(t *testing.T) {
	fifo := makeFifo(t)
	keyframes := make([]float64, 150)
	for i := range keyframes {
		keyframes[i] = float64(i * 2)
	}
	ffprobe := countingFfprobe(t,
		keyframesPrinted(150)+`; read _ < '`+fifo+`'; echo 'read error at packet 150' >&2; exit 1`,
		keyframes...)
	c := newTestCassette(t, "/nonexistent/ffmpeg", ffprobe)
	info := charMediaInfos()[0].info

	// The first 100 keyframes release the request.
	require.NoError(t, answerWithin(t, func() error { return getMaster(context.Background(), c) }))

	openGate(t, fifo) // ffprobe fails now
	require.Eventually(t, func() bool {
		_, cached := c.keyframes.entries.Load("episodehash")
		return !cached
	}, 5*time.Second, time.Millisecond, "the incomplete keyframe index stayed cached")
	require.NoFileExists(t, filepath.Join(c.settings.StreamDir, "episodehash", "keyframes.json"))

	_, err := c.GetVideoIndex(context.Background(), testMediaPath, "episodehash", info, P480, "client", "token")
	require.ErrorContains(t, err, "failed to read the keyframes")
	require.ErrorContains(t, err, "read error at packet 150")
	require.Nil(t, c.getSessionByPath(testMediaPath), "the failed session was kept")

	// The next request starts over: a new extraction, which completes.
	_, err = c.GetVideoIndex(context.Background(), testMediaPath, "episodehash", info, P480, "client", "token")
	require.NoError(t, err)
	waitKeyframesSaved(t, c, "episodehash")
	playlist, err := c.GetVideoIndex(context.Background(), testMediaPath, "episodehash", info, P480, "client", "token")
	require.NoError(t, err)
	require.Contains(t, playlist, "#EXT-X-ENDLIST")
}

// Regression test (#251): ffprobe had no context, so Destroy (a settings save, a new stream, a
// stream shutdown) left a stuck ffprobe running and its requests waiting forever. Destroy must
// kill it and answer the requests.
func TestDestroyKillsAStuckFfprobe(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	ffprobe := writeScript(t, "ffprobe", `echo $$ > '`+pidFile+`'; exec sleep 600`)
	c := newTestCassette(t, "/nonexistent/ffmpeg", ffprobe)

	done := make(chan error, 1)
	go func() { done <- getMaster(context.Background(), c) }()
	var pid int
	require.Eventually(t, func() bool {
		b, err := os.ReadFile(pidFile)
		if err != nil || !strings.HasSuffix(string(b), "\n") {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(b)))
		return err == nil
	}, 5*time.Second, time.Millisecond, "ffprobe never started")

	c.Destroy()
	select {
	case err := <-done:
		require.ErrorIs(t, err, ErrDestroyed)
	case <-time.After(10 * time.Second):
		t.Fatal("the request still waits for an ffprobe its transcoder no longer exists for")
	}
	// The request answered after ffprobe was reaped: it is gone.
	p, err := os.FindProcess(pid)
	if err == nil {
		require.Error(t, p.Signal(syscall.Signal(0)), "the stuck ffprobe is still running")
	}
}

// Regression test (#251): an ffprobe that prints nothing (a network drive that stopped answering)
// was waited for forever. It is killed after the stall timeout and the request gets the reason.
func TestStalledFfprobeTimesOut(t *testing.T) {
	ffprobe := writeScript(t, "ffprobe", `exec sleep 600`)
	c := newTestCassette(t, "/nonexistent/ffmpeg", ffprobe)
	c.keyframes.stallTimeout = 50 * time.Millisecond

	err := answerWithin(t, func() error { return getMaster(context.Background(), c) })
	require.ErrorIs(t, err, errFfprobeStalled)
	require.Nil(t, c.getSessionByPath(testMediaPath), "the failed session was kept")
}

// Regression test (#251): a request waiting for the keyframes didn't watch its own context, so a
// player that left (or switched episode) kept its requests waiting as long as ffprobe ran. The
// request must stop waiting; the session stays for the next request.
func TestRequestStopsWaitingForKeyframesWhenThePlayerLeaves(t *testing.T) {
	requests := map[string]func(ctx context.Context, c *Cassette) error{
		"master playlist": getMaster,
		"video playlist": func(ctx context.Context, c *Cassette) error {
			_, err := c.GetVideoIndex(ctx, testMediaPath, "episodehash", charMediaInfos()[0].info, P480, "client", "token")
			return err
		},
	}
	for name, request := range segmentRequests {
		if name != "video playlist" {
			requests[name] = request
		}
	}
	for name, request := range requests {
		t.Run(name, func(t *testing.T) {
			ffprobe := writeScript(t, "ffprobe", `exec sleep 600`)
			c := newTestCassette(t, "/nonexistent/ffmpeg", ffprobe)

			ctx, cancel := context.WithCancel(context.Background())
			cancel() // the player is gone
			err := answerWithin(t, func() error { return request(ctx, c) })
			require.ErrorIs(t, err, context.Canceled)
			require.NotNil(t, c.getSessionByPath(testMediaPath), "a request that left dropped the session")
		})
	}
}

// A request whose session failed forgets that session only: when a newer session of the same file
// was stored meanwhile (CompareAndDelete in getSession), the newer one stays and keeps working.
func TestFailedSessionDoesNotForgetANewerOne(t *testing.T) {
	fifo := makeFifo(t)
	ffprobe := writeScript(t, "ffprobe", `read _ < '`+fifo+`'; echo 'cannot read the file' >&2; exit 1`)
	c := newTestCassette(t, "/nonexistent/ffmpeg", ffprobe)
	info := charMediaInfos()[0].info

	done := make(chan error, 1)
	go func() {
		_, err := c.getSession(context.Background(), testMediaPath, "episodehash", info)
		done <- err
	}()
	// The goroutine stored this session itself, so it waits on it.
	var failing *Session
	require.Eventually(t, func() bool {
		failing = c.getSessionByPath(testMediaPath)
		return failing != nil
	}, 5*time.Second, time.Millisecond)

	// A newer session of the file, already ready, replaces it meanwhile.
	ready := newKeyframeCache(context.Background())
	ki := &KeyframeIndex{Sha: "newerhash", Keyframes: []float64{0, 2, 4}, IsDone: true}
	ki.ready.Add(1)
	ki.release(nil)
	ready.entries.Store("newerhash", ki)
	logger := zerolog.Nop()
	newer := NewSession(FileSource(testMediaPath, "newerhash", info), &c.settings, c.governor, ready, &logger)
	require.NoError(t, newer.WaitReady(context.Background()))
	c.sessions.Store(fileKey(testMediaPath), newer)

	openGate(t, fifo) // the old session's ffprobe fails now
	select {
	case err := <-done:
		require.ErrorContains(t, err, "cannot read the file")
	case <-time.After(10 * time.Second):
		t.Fatal("the request never got the keyframe error")
	}
	require.Same(t, newer, c.getSessionByPath(testMediaPath), "the failed request forgot the newer session")
	_, err := newer.GetVideoIndex(P480, "token")
	require.NoError(t, err, "the newer session was stopped")
}
