//go:build nvenc

package cassette

// The converted path on the real GPU (plan #100, §13.3): behind the nvenc build tag and
// GARCESLAB_TEST_NVENC=1, run by hand on the GPU machine.
//
//	GARCESLAB_TEST_NVENC=1 go test -tags nvenc -count=1 -v -run 'TestNVENC' ./internal/modules/playback/infrastructure/transcoder/cassette/

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

func requireNVENC(t *testing.T) string {
	t.Helper()
	if os.Getenv("GARCESLAB_TEST_NVENC") != "1" {
		t.Skip("set GARCESLAB_TEST_NVENC=1 on a machine with an NVIDIA GPU to run the NVENC tests")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	return ffmpeg
}

// The same checks as CI's libx264 run, with NVENC: H.264 8-bit, HEVC 10-bit and Hi10p (decoded on
// the CPU) become H.264 8-bit at each tier's size, every segment starting on a keyframe.
func TestNVENCEncodedTiers(t *testing.T) {
	requireNVENC(t)
	runEncodedTiers(t, NVENC())
}

// How many NVENC sessions the driver opens at once (plan §4.4: the guide text uses the measured
// number). Run it with the translation model unloaded. It opens sessions one by one, each a
// 1080p→720p conversion of a test pattern that runs until stopped, and logs the free video
// memory after each, until one fails; then it says whether the session limit or the memory ran
// out first.
func TestNVENCSessionLimit(t *testing.T) {
	ffmpeg := requireNVENC(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	free := func() string {
		out, err := exec.Command("nvidia-smi", "--query-gpu=memory.free", "--format=csv,noheader,nounits").Output()
		if err != nil {
			return "?"
		}
		return strings.TrimSpace(string(out)) + " MiB"
	}
	t.Logf("before: %s free", free())
	for n := 1; n <= 32; n++ {
		cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-re",
			"-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=24",
			"-vf", "format=nv12,hwupload_cuda,scale_cuda=1280:720", "-c:v", "h264_nvenc", "-preset", "p4", "-b:v", "3M",
			"-f", "null", "-")
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		wg.Add(1)
		go func() { defer wg.Done(); done <- cmd.Wait() }()
		select {
		case err := <-done:
			msg := stderr.String()
			cause := "something else"
			switch {
			case strings.Contains(msg, "OpenEncodeSessionEx failed: incompatible client key") || strings.Contains(msg, "out of memory") || strings.Contains(msg, "CUDA_ERROR_OUT_OF_MEMORY"):
				cause = "the video memory"
			case strings.Contains(msg, "OpenEncodeSessionEx failed"):
				cause = "the driver's session limit"
			}
			t.Logf("session %d failed (%v): %s ran out first. ffmpeg said: %s", n, err, cause, strings.TrimSpace(msg))
			fmt.Printf("NVENC sessions opened at once: %d\n", n-1)
			return
		case <-time.After(3 * time.Second):
			t.Logf("session %d running, %s free", n, free())
		}
	}
	t.Logf("32 sessions opened: no limit reached")
}
