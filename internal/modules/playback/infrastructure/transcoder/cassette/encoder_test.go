package cassette

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The NVENC encoder's exact ffmpeg arguments per kind of source (plan §13.3: CI has no GPU, so the
// commands are checked as goldens).
func TestNVENCArgumentGoldens(t *testing.T) {
	tier := EncodeTier{Quality: P720, Width: 1280, Height: 720, VideoKbps: 3000, MaxKbps: 3300}
	common := " -c:v h264_nvenc -preset p4 -rc vbr -profile:v high -b:v 3000k -maxrate 3300k -bufsize 6600k" +
		" -forced-idr 1 -no-scenecut 1 -force_key_frames expr:gte(t,n_forced*4)"
	for _, tc := range []struct {
		name   string
		in     EncodeInput
		input  string
		output string
	}{
		{"H.264 8-bit: decoded and scaled on the GPU", EncodeInput{Codec: "h264", BitDepth: 8, Width: 1920, Height: 1080},
			"-hwaccel cuda -hwaccel_output_format cuda", "-map 0:V:0 -vf scale_cuda=1280:720:format=nv12" + common},
		{"HEVC 10-bit: decoded on the GPU, made 8-bit nv12 by scale_cuda", EncodeInput{Codec: "hevc", BitDepth: 10, Width: 1920, Height: 1080},
			"-hwaccel cuda -hwaccel_output_format cuda", "-map 0:V:0 -vf scale_cuda=1280:720:format=nv12" + common},
		{"AV1 10-bit: decoded on the GPU", EncodeInput{Codec: "av1", BitDepth: 10, Width: 1920, Height: 1080},
			"-hwaccel cuda -hwaccel_output_format cuda", "-map 0:V:0 -vf scale_cuda=1280:720:format=nv12" + common},
		{"Hi10p: decoded on the CPU with two threads (NVDEC can't), uploaded, scaled and encoded on the GPU", EncodeInput{Codec: "h264", BitDepth: 10, Width: 1920, Height: 1080},
			"-threads 2", "-map 0:V:0 -vf format=nv12,hwupload_cuda,scale_cuda=1280:720" + common},
		{"H.264 of unknown bit depth: decoded on the CPU, to be safe", EncodeInput{Codec: "h264", Width: 1920, Height: 1080},
			"-threads 2", "-map 0:V:0 -vf format=nv12,hwupload_cuda,scale_cuda=1280:720" + common},
		{"AV1 12-bit: decoded on the CPU", EncodeInput{Codec: "av1", BitDepth: 12, Width: 1920, Height: 1080},
			"-threads 2", "-map 0:V:0 -vf format=nv12,hwupload_cuda,scale_cuda=1280:720" + common},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, out := NVENC().Args(tc.in, tier)
			require.Equal(t, tc.input, strings.Join(in, " "))
			require.Equal(t, tc.output, strings.Join(out, " "))
			require.NotContains(t, strings.Join(out, " "), "libx264")
		})
	}
}

func TestX264Arguments(t *testing.T) {
	in, out := X264().Args(EncodeInput{Codec: "hevc", BitDepth: 10}, EncodeTier{Width: 854, Height: 480, VideoKbps: 1200, MaxKbps: 1400})
	require.Empty(t, in)
	require.Equal(t, "-map 0:V:0 -vf scale=854:480,format=yuv420p -c:v libx264 -preset veryfast -profile:v high"+
		" -b:v 1200k -maxrate 1400k -bufsize 2800k -sc_threshold 0 -force_key_frames expr:gte(t,n_forced*4)", strings.Join(out, " "))
}

// libx264 only when GARCESLAB_VIDEO_ENCODER=x264 says so: never as a fallback.
func TestEncoderFromEnv(t *testing.T) {
	env := func(v string) func(string) string { return func(string) string { return v } }
	require.Equal(t, "nvenc", EncoderFromEnv(env("")).Name())
	require.Equal(t, "nvenc", EncoderFromEnv(env("cpu")).Name())
	require.Equal(t, "x264", EncoderFromEnv(env("x264")).Name())
	require.Equal(t, "x264", EncoderFromEnv(env(" X264 ")).Name())
	require.False(t, CPUEncodingAllowed(env("")))
	require.True(t, CPUEncodingAllowed(env("x264")))
}

func TestFitTierAndFixedKeyframes(t *testing.T) {
	for _, tc := range []struct {
		in         EncodeInput
		boxW, boxH int
		w, h       int
	}{
		{EncodeInput{Width: 1920, Height: 1080}, 1280, 720, 1280, 720},
		{EncodeInput{Width: 1920, Height: 800}, 1280, 720, 1280, 532},  // wide: fits by width
		{EncodeInput{Width: 1440, Height: 1080}, 1280, 720, 960, 720},  // 4:3: fits by height
		{EncodeInput{Width: 1280, Height: 720}, 1920, 1080, 1280, 720}, // never upscaled
		{EncodeInput{Width: 853, Height: 481}, 854, 480, 850, 480},     // even sides
		{EncodeInput{}, 854, 480, 854, 480},
	} {
		w, h := FitTier(tc.in, tc.boxW, tc.boxH)
		require.Equal(t, [2]int{tc.w, tc.h}, [2]int{w, h}, "%+v in %dx%d", tc.in, tc.boxW, tc.boxH)
	}
	require.Equal(t, []float64{0, 4, 8}, FixedKeyframes(10))
	require.Equal(t, []float64{0, 4}, FixedKeyframes(8))
	require.Equal(t, []float64{0}, FixedKeyframes(0))
}
