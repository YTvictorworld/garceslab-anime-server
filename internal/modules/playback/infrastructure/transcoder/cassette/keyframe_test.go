package cassette

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// newTestCassette builds a cassette that runs the given ffmpeg and ffprobe.
func newTestCassette(t *testing.T, ffmpegPath, ffprobePath string) *Cassette {
	t.Helper()
	logger := zerolog.Nop()
	c, err := New(&NewCassetteOptions{
		Logger:      &logger,
		HwAccelKind: "cpu", AllowCPUVideoEncoding: true,
		TempOutDir:  t.TempDir(),
		FfmpegPath:  ffmpegPath,
		FfprobePath: ffprobePath,
	})
	require.NoError(t, err)
	t.Cleanup(c.Destroy)
	return c
}

// writeScript writes an executable shell script (the fake ffmpeg and ffprobe of these tests).
func writeScript(t *testing.T, name, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses shell scripts as fake ffmpeg/ffprobe")
	}
	p := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755))
	return p
}

// waitKeyframesSaved waits until the keyframe extraction of hash wrote keyframes.json, its last
// step (it runs on after the first keyframes released the requests, and would write into the
// test's temporary folder while it is removed).
func waitKeyframesSaved(t *testing.T, c *Cassette, hash string) {
	t.Helper()
	saved := filepath.Join(c.settings.StreamDir, hash, "keyframes.json")
	require.Eventually(t, func() bool {
		_, err := os.Stat(saved)
		return err == nil
	}, 5*time.Second, time.Millisecond)
}

// getMasterConcurrently asks n requests for the master playlist at once and returns their errors,
// failing the test if any of them is still waiting after a few seconds.
func getMasterConcurrently(t *testing.T, c *Cassette, n int) []error {
	t.Helper()
	info := charMediaInfos()[0].info
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = c.GetMaster(context.Background(), "/media/episode.mkv", "episodehash", info, "client", "token")
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("transcode request still waiting for the keyframes: it would never answer")
	}
	return errs
}

// Regression test (#244): when ffprobe can't start (wrong path in the settings, or missing), the
// keyframe extraction returned without releasing the requests waiting for the first keyframes, so
// asking for a transcoded stream of a local file never answered, and neither did every later
// request for the same file (the stuck index stayed cached). Every waiting request must get an
// error, and so must a later one.
func TestTranscodeRequestFailsWhenFfprobeCannotStart(t *testing.T) {
	c := newTestCassette(t, "/nonexistent/ffmpeg", "/nonexistent/ffprobe")

	for _, err := range getMasterConcurrently(t, c, 3) {
		require.ErrorContains(t, err, "failed to read the keyframes")
	}
	// A later request tries again (the failed index isn't cached) and fails the same way.
	for _, err := range getMasterConcurrently(t, c, 1) {
		require.ErrorContains(t, err, "failed to read the keyframes")
	}
}

// Same bug, second path (#244): ffprobe starts but reads no keyframe, and the fallback (keyframes
// every 2 s from the duration) can't read the duration either.
func TestTranscodeRequestFailsWhenNoKeyframeAndNoDuration(t *testing.T) {
	ffprobe := writeScript(t, "ffprobe", "exit 0") // prints nothing, for keyframes and for the duration
	c := newTestCassette(t, "/nonexistent/ffmpeg", ffprobe)

	for _, err := range getMasterConcurrently(t, c, 2) {
		require.ErrorContains(t, err, "failed to read the keyframes")
	}
}

// The working path still works: the keyframes ffprobe prints are the index's.
func TestTranscodeRequestReadsTheKeyframes(t *testing.T) {
	ffprobe := writeScript(t, "ffprobe", `printf '0.000000,K__\n1.000000,___\n2.000000,K__\n4.000000,K__\n'`)
	c := newTestCassette(t, "/nonexistent/ffmpeg", ffprobe)

	for _, err := range getMasterConcurrently(t, c, 2) {
		require.NoError(t, err)
	}
	waitKeyframesSaved(t, c, "episodehash")
	s := c.getSessionByPath("/media/episode.mkv")
	require.NotNil(t, s)
	length, done := s.Keyframes.Length()
	require.True(t, done)
	require.Equal(t, []float64{0, 2, 4}, s.Keyframes.Slice(0, length))
}
