package budget

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

// Status is the video converter's self-check (plan #100 §4.3), shown in the admin settings.
type Status struct {
	Ready bool
	// Reason says, in plain words, why conversion is unavailable ("" when ready).
	Reason string
	// Encoder is "nvenc" or "x264"; GPU and Driver come from nvidia-smi when it answers.
	Encoder string
	GPU     string
	Driver  string
	At      time.Time
}

// Message is the line the admin settings show.
func (s Status) Message() string {
	if !s.Ready {
		return "Video conversion unavailable: " + s.Reason
	}
	if s.Encoder == "x264" {
		return "Video conversion: ready (CPU encoder, for development machines only)"
	}
	if s.GPU != "" && s.Driver != "" {
		return "Video conversion: ready (" + s.GPU + ", driver " + s.Driver + ")"
	}
	if s.GPU != "" {
		return "Video conversion: ready (" + s.GPU + ")"
	}
	return "Video conversion: ready"
}

// Runner runs a program and returns its combined output (exec in production, a fake in tests).
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// ExecRunner runs programs with exec.
func ExecRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// SelfCheck runs a one-second test encode with the encoder and reads the GPU's name and driver.
type SelfCheck struct {
	// Ffmpeg returns the ffmpeg to check (the settings' path; nil or "": ffmpeg).
	Ffmpeg func() string
	// Encoder is "nvenc" or "x264" (GARCESLAB_VIDEO_ENCODER).
	Encoder string
	Run     Runner
	Logger  *zerolog.Logger
	Now     func() time.Time

	mu   sync.Mutex
	last Status
}

// Status is the last check's result (not ready until the first check ran).
func (c *SelfCheck) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last.At.IsZero() {
		return Status{Reason: "the video converter is being checked"}
	}
	return c.last
}

// Check runs the check now and keeps its result.
func (c *SelfCheck) Check(ctx context.Context) Status {
	st := c.check(ctx)
	if c.Now != nil {
		st.At = c.Now()
	} else {
		st.At = time.Now()
	}
	c.mu.Lock()
	c.last = st
	c.mu.Unlock()
	if c.Logger != nil {
		ev := c.Logger.Info()
		if !st.Ready {
			ev = c.Logger.Warn()
		}
		ev.Str("encoder", st.Encoder).Msg("playback: " + st.Message())
	}
	return st
}

func (c *SelfCheck) check(ctx context.Context) Status {
	run := c.Run
	if run == nil {
		run = ExecRunner
	}
	ffmpeg := ""
	if c.Ffmpeg != nil {
		ffmpeg = c.Ffmpeg()
	}
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	st := Status{Encoder: c.Encoder}
	if c.Encoder == "x264" {
		st.Ready = true
		return st
	}
	st.Encoder = "nvenc"
	if out, err := run(ctx, "nvidia-smi", "--query-gpu=name,driver_version", "--format=csv,noheader"); err == nil {
		line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
		if name, driver, ok := strings.Cut(line, ","); ok {
			st.GPU, st.Driver = strings.TrimSpace(name), strings.TrimSpace(driver)
		}
	}
	tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := run(tctx, ffmpeg, "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=256x144:rate=25:duration=1",
		"-vf", "format=nv12,hwupload_cuda", "-c:v", "h264_nvenc", "-f", "null", "-")
	if err == nil {
		st.Ready = true
		return st
	}
	st.Reason = reasonFor(string(out), err)
	return st
}

// reasonFor turns ffmpeg's failure into plain words.
func reasonFor(out string, err error) string {
	var notFound *exec.Error
	switch {
	case errors.As(err, &notFound):
		return "the server's video converter (ffmpeg) wasn't found"
	case strings.Contains(out, "Required:") && strings.Contains(out, "Found:"):
		return "the GPU driver is older than this server's video converter needs"
	case strings.Contains(out, "No NVENC capable devices found"), strings.Contains(out, "CUDA_ERROR_NO_DEVICE"),
		strings.Contains(out, "Cannot load libcuda"), strings.Contains(out, "Cannot load libnvidia-encode"),
		strings.Contains(out, "Could not dynamically load CUDA"), strings.Contains(out, "No device available"):
		return "no NVIDIA GPU is available to the server"
	case strings.Contains(out, "Unknown encoder") || strings.Contains(out, "No such filter"):
		return "the server's video converter can't use the GPU"
	case errors.Is(err, context.DeadlineExceeded):
		return "the GPU didn't answer in time"
	}
	return "the GPU couldn't open the video encoder"
}

// FreeMemory reads the GPU's free video memory with nvidia-smi (ok false when it can't).
func FreeMemory(run Runner) func(ctx context.Context) (int, bool) {
	if run == nil {
		run = ExecRunner
	}
	return func(ctx context.Context) (int, bool) {
		tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		out, err := run(tctx, "nvidia-smi", "--query-gpu=memory.free", "--format=csv,noheader,nounits")
		if err != nil {
			return 0, false
		}
		v, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]))
		if err != nil || v < 0 {
			return 0, false
		}
		return v, true
	}
}
