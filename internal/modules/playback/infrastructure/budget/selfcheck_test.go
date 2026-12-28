package budget

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func fakeRunner(smi, ffmpegOut string, ffmpegErr error) Runner {
	return func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name == "nvidia-smi" {
			if smi == "" {
				return nil, errors.New("not found")
			}
			if strings.Contains(strings.Join(args, " "), "memory.free") {
				return []byte(smi), nil
			}
			return []byte(smi), nil
		}
		return []byte(ffmpegOut), ffmpegErr
	}
}

func TestSelfCheck(t *testing.T) {
	ctx := context.Background()
	c := &SelfCheck{Encoder: "nvenc", Run: fakeRunner("NVIDIA GeForce RTX 3050 Laptop GPU, 595.71.05\n", "", nil)}
	require.False(t, c.Status().Ready, "not ready before the first check")
	st := c.Check(ctx)
	require.True(t, st.Ready)
	require.Equal(t, "Video conversion: ready (NVIDIA GeForce RTX 3050 Laptop GPU, driver 595.71.05)", st.Message())
	require.Equal(t, st, c.Status())

	for out, want := range map[string]string{
		"[h264_nvenc] Driver does not support the required nvenc API version. Required: 13.1 Found: 13.0": "the GPU driver is older than this server's video converter needs",
		"[h264_nvenc] Cannot load libcuda.so.1":                                                           "no NVIDIA GPU is available to the server",
		"[AVHWDeviceContext] cu->cuInit(0) failed -> CUDA_ERROR_NO_DEVICE":                                "no NVIDIA GPU is available to the server",
		"Unknown encoder 'h264_nvenc'":                                                                    "the server's video converter can't use the GPU",
		"something else":                                                                                  "the GPU couldn't open the video encoder",
	} {
		st := (&SelfCheck{Encoder: "nvenc", Run: fakeRunner("", out, errors.New("exit status 1"))}).Check(ctx)
		require.False(t, st.Ready, out)
		require.Equal(t, "Video conversion unavailable: "+want, st.Message(), out)
	}
	st = (&SelfCheck{Encoder: "nvenc", Run: fakeRunner("", "", &exec.Error{Name: "ffmpeg", Err: exec.ErrNotFound})}).Check(ctx)
	require.Contains(t, st.Message(), "wasn't found")

	st = (&SelfCheck{Encoder: "x264"}).Check(ctx)
	require.True(t, st.Ready)
	require.Contains(t, st.Message(), "CPU encoder, for development machines only")
}

func TestFreeMemory(t *testing.T) {
	free, ok := FreeMemory(fakeRunner("812\n", "", nil))(context.Background())
	require.True(t, ok)
	require.Equal(t, 812, free)
	_, ok = FreeMemory(fakeRunner("", "", nil))(context.Background())
	require.False(t, ok)
	_, ok = FreeMemory(fakeRunner("N/A", "", nil))(context.Background())
	require.False(t, ok)
}
