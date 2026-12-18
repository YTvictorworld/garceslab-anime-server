package cassette

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// Tests for #258: the keyframe extraction of a cut-off file, the second ffprobe of the fallback
// for files with at most one keyframe, and the log of an extraction stopped by Destroy.

// Regression test (#258): on a cut-off file (an unfinished download) ffprobe prints the keyframes
// it could read, says "File ended prematurely" on stderr and exits 0. The partial index was
// marked done and saved to keyframes.json, so the playlist ended early for good. The request must
// get the error, nothing is saved, and the next request reads the file again.
func TestCutOffFileIsNotSavedAsFullyIndexed(t *testing.T) {
	// The test file lasts 1440.5 s; the first read stops at 4 s, the second reads it all.
	keyframes := make([]float64, 721)
	for i := range keyframes {
		keyframes[i] = float64(i * 2)
	}
	ffprobe := countingFfprobe(t,
		`printf '0.000000,K__\n2.000000,K__\n4.000000,K__\n'; echo '[matroska,webm @ 0x5581] File ended prematurely' >&2; exit 0`,
		keyframes...)
	c := newTestCassette(t, "/nonexistent/ffmpeg", ffprobe)

	err := answerWithin(t, func() error { return getMaster(context.Background(), c) })
	require.ErrorContains(t, err, "failed to read the keyframes")
	require.ErrorContains(t, err, "File ended prematurely")
	require.NoFileExists(t, filepath.Join(c.settings.StreamDir, "episodehash", "keyframes.json"),
		"the index of a cut-off file was saved as complete")

	require.NoError(t, answerWithin(t, func() error { return getMaster(context.Background(), c) }))
	waitKeyframesSaved(t, c, "episodehash")
	s := c.getSessionByPath(testMediaPath)
	require.NotNil(t, s)
	length, done := s.Keyframes.Length()
	require.True(t, done)
	require.Equal(t, keyframes, s.Keyframes.Slice(0, length))
}

// A file read to the end is still indexed when ffprobe also reported a harmless error on the way
// (a damaged frame): only a read that stops well before the file's duration is a failure.
func TestFfprobeErrorOnAFileReadToTheEndIsAccepted(t *testing.T) {
	ffprobe := writeScript(t, "ffprobe", keyframesPrinted(721)+`; echo '[h264 @ 0x5581] error while decoding MB 12 7' >&2`)
	c := newTestCassette(t, "/nonexistent/ffmpeg", ffprobe)

	require.NoError(t, answerWithin(t, func() error { return getMaster(context.Background(), c) }))
	waitKeyframesSaved(t, c, "episodehash")
	s := c.getSessionByPath(testMediaPath)
	require.NotNil(t, s)
	length, done := s.Keyframes.Length()
	require.True(t, done)
	require.EqualValues(t, 721, length)
}

// Regression test (#258): for a file with at most one keyframe, the extraction asks ffprobe for
// the file's duration with a second call, which had no context: Destroy didn't stop it and the
// requests waited for its own 40 s timeout. Destroy must kill it and answer the requests.
func TestDestroyKillsAStuckDurationFfprobe(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	ffprobe := writeScript(t, "ffprobe", `case "$*" in
*-show_format*) echo $$ > '`+pidFile+`'; exec sleep 600 ;;
esac
printf '0.000000,K__\n'`)
	c := newTestCassette(t, "/nonexistent/ffmpeg", ffprobe)

	done := make(chan error, 1)
	go func() { done <- getMaster(context.Background(), c) }()
	require.Eventually(t, func() bool {
		b, err := os.ReadFile(pidFile)
		if err != nil || !strings.HasSuffix(string(b), "\n") {
			return false
		}
		_, err = strconv.Atoi(strings.TrimSpace(string(b)))
		return err == nil
	}, 5*time.Second, time.Millisecond, "the duration ffprobe never started")

	c.Destroy()
	select {
	case err := <-done:
		require.ErrorIs(t, err, ErrDestroyed)
	case <-time.After(10 * time.Second):
		t.Fatal("the request still waits for a duration ffprobe its transcoder no longer exists for")
	}
}

// syncBuffer is a log destination the extraction goroutine and the test can use at once.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Regression test (#258): an extraction that Destroy stopped on purpose (a settings save, a new
// stream) was logged as an error. It is logged at debug level; a real failure stays an error.
func TestExtractionStoppedByDestroyIsNotLoggedAsAnError(t *testing.T) {
	started := filepath.Join(t.TempDir(), "started")
	ffprobe := writeScript(t, "ffprobe", `: > '`+started+`'; exec sleep 600`)
	var logs syncBuffer
	logger := zerolog.New(&logs).Level(zerolog.DebugLevel)
	c, err := New(&NewCassetteOptions{
		Logger:      &logger,
		HwAccelKind: "cpu",
		TempOutDir:  t.TempDir(),
		FfmpegPath:  "/nonexistent/ffmpeg",
		FfprobePath: ffprobe,
	})
	require.NoError(t, err)
	t.Cleanup(c.Destroy)

	done := make(chan error, 1)
	go func() { done <- getMaster(context.Background(), c) }()
	require.Eventually(t, func() bool {
		_, err := os.Stat(started)
		return err == nil
	}, 5*time.Second, time.Millisecond, "ffprobe never started")
	c.Destroy()
	select {
	case err := <-done:
		require.ErrorIs(t, err, ErrDestroyed)
	case <-time.After(10 * time.Second):
		t.Fatal("the request never got an answer")
	}

	// The extraction logged before it answered the request.
	var stopped string
	for _, line := range strings.Split(logs.String(), "\n") {
		if strings.Contains(line, "keyframe") && strings.Contains(line, "stopped") {
			stopped = line
		}
		require.NotContains(t, line, `"level":"error"`, "a stop on purpose was logged as an error: %s", line)
	}
	require.Contains(t, stopped, `"level":"debug"`, "the stop was not logged at debug level")
}
