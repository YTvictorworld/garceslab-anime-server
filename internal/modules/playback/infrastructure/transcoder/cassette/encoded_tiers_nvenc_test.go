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
	"strconv"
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
// memory after each and what each session took on average, until one fails; then it says whether
// the driver's session limit or the memory ran out first (nvencFailureCause: the driver's cap
// answers "incompatible client key" whatever the free memory is).
func TestNVENCSessionLimit(t *testing.T) {
	ffmpeg := requireNVENC(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	free := func() (int, bool) {
		out, err := exec.Command("nvidia-smi", "--query-gpu=memory.free", "--format=csv,noheader,nounits").Output()
		if err != nil {
			return 0, false
		}
		// One line per GPU: the first.
		line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
		n, err := strconv.Atoi(strings.TrimSpace(line))
		return n, err == nil
	}
	show := func(n int, ok bool) string {
		if !ok {
			return "? MiB"
		}
		return fmt.Sprintf("%d MiB", n)
	}
	before, beforeOK := free()
	t.Logf("before: %s free", show(before, beforeOK))
	lastFree, lastOK := before, beforeOK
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
			msg := strings.TrimSpace(stderr.String())
			cause := nvencFailureCause(msg, lastFree, lastOK)
			t.Logf("session %d failed (%v) with %s free: %s ran out first. ffmpeg said: %s", n, err, show(lastFree, lastOK), cause, msg)
			if beforeOK && lastOK && n > 1 {
				t.Logf("each session took about %d MiB of video memory", (before-lastFree)/(n-1))
			}
			fmt.Printf("NVENC sessions opened at once: %d (then %s)\n", n-1, cause)
			return
		case <-time.After(3 * time.Second):
			lastFree, lastOK = free()
			t.Logf("session %d running, %s free", n, show(lastFree, lastOK))
		}
	}
	t.Logf("32 sessions opened: no limit reached")
}
