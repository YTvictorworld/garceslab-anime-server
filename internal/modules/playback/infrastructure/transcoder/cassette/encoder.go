package cassette

import (
	"fmt"
	"math"
	"os"
	"strings"
)

// The video encoders of the converted path (plan #100, §4.3). Video is only ever encoded on the
// GPU: NVENC, decoding on the GPU too (NVDEC, scale_cuda) when it can, on the CPU for what NVDEC
// can't decode (H.264 10-bit, "Hi10p"). libx264 exists only for CI and development machines
// without an NVIDIA GPU, chosen by GARCESLAB_VIDEO_ENCODER=x264, never by itself (§4.5: a CPU
// encode would overheat the mini PC within minutes).

// EnvVideoEncoder chooses the encoder: "x264" (CI, development) or anything else (NVENC).
const EnvVideoEncoder = "GARCESLAB_VIDEO_ENCODER"

// SegmentSeconds is the converted path's segment length: fixed, with a keyframe forced on each
// boundary, so no index of the source is needed and any segment can be made on its own.
const SegmentSeconds = 4

// EncodeInput describes the video being converted.
type EncodeInput struct {
	// Codec is the domain's codec name: "h264", "hevc", "av1", ...
	Codec    string
	BitDepth int
	Width    int
	Height   int
}

// EncodeTier is one converted output: the video scaled to fit Width×Height, keeping its shape,
// never above its own size, at VideoKbps (peak MaxKbps).
type EncodeTier struct {
	Quality   Quality
	Width     int
	Height    int
	VideoKbps int
	MaxKbps   int
}

// VideoEncoder builds ffmpeg's arguments for one tier: the input's (before -i: how to decode)
// and the output's (the video stream's filters and encoder; the segmenting is the pipeline's).
type VideoEncoder interface {
	Name() string
	Args(in EncodeInput, tier EncodeTier) (input, output []string)
}

// EncoderFromEnv is the encoder GARCESLAB_VIDEO_ENCODER names: libx264 for "x264", NVENC
// otherwise.
func EncoderFromEnv(getenv func(string) string) VideoEncoder {
	if getenv == nil {
		getenv = os.Getenv
	}
	if CPUEncodingAllowed(getenv) {
		return X264()
	}
	return NVENC()
}

// CPUEncodingAllowed reports whether video may be encoded on the CPU: only when
// GARCESLAB_VIDEO_ENCODER=x264 (CI and development machines).
func CPUEncodingAllowed(getenv func(string) string) bool {
	if getenv == nil {
		getenv = os.Getenv
	}
	return strings.EqualFold(strings.TrimSpace(getenv(EnvVideoEncoder)), "x264")
}

// FitTier is the output size for a tier: the source scaled to fit the tier's box, keeping its
// shape, never larger than the source, both sides even.
func FitTier(in EncodeInput, boxW, boxH int) (int, int) {
	if in.Width <= 0 || in.Height <= 0 {
		return even(boxW), even(boxH)
	}
	scale := math.Min(1, math.Min(float64(boxW)/float64(in.Width), float64(boxH)/float64(in.Height)))
	return even(int(math.Round(float64(in.Width) * scale))), even(int(math.Round(float64(in.Height) * scale)))
}

func even(v int) int {
	if v < 2 {
		return 2
	}
	return v - v%2
}

// forceKeyframes puts a keyframe on every segment boundary (source time, with -copyts).
func forceKeyframes() []string {
	return []string{"-force_key_frames", fmt.Sprintf("expr:gte(t,n_forced*%d)", SegmentSeconds)}
}

func rateArgs(t EncodeTier) []string {
	return []string{
		"-b:v", fmt.Sprintf("%dk", t.VideoKbps),
		"-maxrate", fmt.Sprintf("%dk", t.MaxKbps),
		"-bufsize", fmt.Sprintf("%dk", 2*t.MaxKbps),
	}
}

type nvenc struct{}

// NVENC encodes with h264_nvenc, decoding on the GPU when NVDEC can.
func NVENC() VideoEncoder { return nvenc{} }

func (nvenc) Name() string { return "nvenc" }

// gpuDecodes reports whether NVDEC (Ampere, the RTX 3050) decodes the input: H.264 8-bit only
// (an H.264 whose bit depth couldn't be read is decoded on the CPU, to be safe), HEVC 8/10/12-bit,
// AV1 8/10-bit.
func gpuDecodes(in EncodeInput) bool {
	switch in.Codec {
	case "h264":
		return in.BitDepth == 8
	case "hevc":
		return true
	case "av1":
		return in.BitDepth > 0 && in.BitDepth <= 10
	}
	return false
}

func (nvenc) Args(in EncodeInput, t EncodeTier) (input, output []string) {
	w, h := t.Width, t.Height
	var filter string
	if gpuDecodes(in) {
		// The frames never leave the GPU; scale_cuda also turns a 10-bit source into 8-bit nv12.
		input = []string{"-hwaccel", "cuda", "-hwaccel_output_format", "cuda"}
		filter = fmt.Sprintf("scale_cuda=%d:%d:format=nv12", w, h)
	} else {
		// Decoded on the CPU (Hi10p: NVDEC can't), made 8-bit there, then uploaded. Two decoder
		// threads: flat out, the decoder took about 3 of the mini PC's 12 threads and drove the
		// CPU past 90 °C; paced (pacing.go) two are plenty for 1.5 times playing speed.
		input = []string{"-threads", "2"}
		filter = fmt.Sprintf("format=nv12,hwupload_cuda,scale_cuda=%d:%d", w, h)
	}
	output = []string{"-map", "0:V:0", "-vf", filter,
		"-c:v", "h264_nvenc", "-preset", "p4", "-rc", "vbr", "-profile:v", "high"}
	output = append(output, rateArgs(t)...)
	output = append(output, "-forced-idr", "1", "-no-scenecut", "1")
	output = append(output, forceKeyframes()...)
	return input, output
}

type x264 struct{}

// X264 encodes with libx264 on the CPU: CI and development machines only (EnvVideoEncoder).
func X264() VideoEncoder { return x264{} }

func (x264) Name() string { return "x264" }

func (x264) Args(_ EncodeInput, t EncodeTier) (input, output []string) {
	output = []string{"-map", "0:V:0", "-vf", fmt.Sprintf("scale=%d:%d,format=yuv420p", t.Width, t.Height),
		"-c:v", "libx264", "-preset", "veryfast", "-profile:v", "high"}
	output = append(output, rateArgs(t)...)
	output = append(output, "-sc_threshold", "0")
	output = append(output, forceKeyframes()...)
	return []string{}, output
}

// FixedKeyframes are a converted session's segment starts: every SegmentSeconds from 0 to the
// duration.
func FixedKeyframes(duration float64) []float64 {
	if duration <= 0 {
		return []float64{0}
	}
	n := int(math.Ceil(duration / SegmentSeconds))
	out := make([]float64, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, float64(i*SegmentSeconds))
	}
	return out
}
