package cassette

// TestNVENCSessionLimit's verdict (encoded_tiers_nvenc_test.go, run by hand on the GPU machine),
// kept apart so it is tested on every run. On the test server's RTX 3050 Laptop (driver
// 595.71.05) the 13th session failed with "OpenEncodeSessionEx failed: incompatible client key
// (21)" while 2077 MiB were free, and the test said "the video memory ran out first": the
// GeForce driver's session cap answers with that error (and some drivers with "out of memory"
// from the encoder) whatever the free memory is.

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// nvencLowMemoryMiB is the free video memory under which a failed session counts as the memory
// running out: about what one more session takes with a margin (140 MiB measured, 400 MiB is the
// server's floor to start a GPU ffmpeg).
const nvencLowMemoryMiB = 400

// nvencFailureCause says why a new NVENC session failed, from ffmpeg's error and the free video
// memory read just before (freeKnown false: nvidia-smi couldn't say).
func nvencFailureCause(stderr string, freeMiB int, freeKnown bool) string {
	lowMemory := freeKnown && freeMiB < nvencLowMemoryMiB
	switch {
	case strings.Contains(stderr, "CUDA_ERROR_OUT_OF_MEMORY") || strings.Contains(stderr, "cuMemAlloc"):
		// CUDA itself couldn't allocate: the memory, whatever the encoder would have said.
		return "the video memory"
	case strings.Contains(stderr, "incompatible client key"):
		// NV_ENC_ERR_INCOMPATIBLE_CLIENT_KEY (21): the GeForce driver's cap of encode sessions.
		return "the driver's session limit"
	case strings.Contains(stderr, "OpenEncodeSessionEx failed") && strings.Contains(stderr, "out of memory"):
		// NV_ENC_ERR_OUT_OF_MEMORY (10): what some drivers answer at the session cap too; only
		// the free memory tells them apart.
		if lowMemory {
			return "the video memory"
		}
		if freeKnown {
			return "the driver's session limit"
		}
		return "the driver's session limit or the video memory (the free memory couldn't be read)"
	case strings.Contains(stderr, "OpenEncodeSessionEx failed"):
		return "the driver's session limit"
	case lowMemory:
		return "the video memory"
	}
	return "something else"
}

func TestNVENCFailureCause(t *testing.T) {
	const keyErr = "[h264_nvenc @ 0x5581] OpenEncodeSessionEx failed: incompatible client key (21): (no details)\n[vost#0:0/h264_nvenc @ 0x55] Error while opening encoder"
	const encOOM = "[h264_nvenc @ 0x5581] OpenEncodeSessionEx failed: out of memory (10): (no details)"
	const cudaOOM = "[h264_nvenc @ 0x5581] cuMemAlloc failed -> CUDA_ERROR_OUT_OF_MEMORY: out of memory"
	cases := []struct {
		name   string
		stderr string
		free   int
		known  bool
		want   string
	}{
		{"the test server's 13th session: the key error with 2 GB free", keyErr, 2077, true, "the driver's session limit"},
		{"the key error with little memory free is still the driver's cap", keyErr, 100, true, "the driver's session limit"},
		{"the encoder's out of memory with plenty free: the driver's cap", encOOM, 2077, true, "the driver's session limit"},
		{"the encoder's out of memory with little free: the memory", encOOM, 150, true, "the video memory"},
		{"the encoder's out of memory, free memory unknown", encOOM, 0, false, "the driver's session limit or the video memory (the free memory couldn't be read)"},
		{"CUDA couldn't allocate: the memory", cudaOOM, 2077, true, "the video memory"},
		{"another open failure", "OpenEncodeSessionEx failed: unsupported device (2)", 2077, true, "the driver's session limit"},
		{"something unrelated with plenty free", "Conversion failed!", 2077, true, "something else"},
		{"something unrelated with little free", "Conversion failed!", 50, true, "the video memory"},
	}
	for _, c := range cases {
		require.Equal(t, c.want, nvencFailureCause(c.stderr, c.free, c.known), c.name)
	}
}
