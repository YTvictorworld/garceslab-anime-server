package cassette

// Characterization test of the transcoder (cassette) before refactor step S-15 (d) moves it into
// the playback module (infrastructure/transcoder) and turns its package variables (the quality
// list, the custom flag patterns, the deleted head, the keyframe cache) into values built in
// constructors. It locks what the transcoder produces without running ffmpeg: the quality ladder,
// the audio decisions, the bitrates, the HLS playlists, the hardware acceleration profiles and
// their video filters, the custom profile checks and the small parsers. The expected output is a
// golden file in testdata/; regenerate it only on purpose:
//
//	go test ./internal/mediastream/cassette -run Characterization -update-golden

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/modules/playback/infrastructure/transcoder/videofile"
	"strings"
	"testing"

	"github.com/goccy/go-json"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

func charStr(s string) *string { return &s }

// charPanic returns what f panics with ("" if it doesn't).
func charPanic(f func()) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint(r)
		}
	}()
	f()
	return ""
}

// charMediaInfos are the sources the ladder and the playlists are built for.
func charMediaInfos() []struct {
	name string
	info *videofile.MediaInfo
} {
	return []struct {
		name string
		info *videofile.MediaInfo
	}{
		{"h264 1080p, 8 Mbps, two audio tracks", &videofile.MediaInfo{
			Duration: 1440.5,
			Video:    &videofile.Video{Codec: "h264", MimeCodec: charStr("avc1.640028"), Width: 1920, Height: 1080, Bitrate: 8_000_000, PixFmt: "yuv420p"},
			Audios: []videofile.Audio{
				{Index: 0, Title: charStr("Japanese 5.1"), Language: charStr("jpn"), Codec: "aac", IsDefault: true, Channels: 6},
				{Index: 1, Language: charStr("eng"), Codec: "opus", Channels: 2},
			},
		}},
		{"hevc 10-bit 1080p, unknown bitrate, untitled audio", &videofile.MediaInfo{
			Duration: 1420,
			Video:    &videofile.Video{Codec: "hevc", MimeCodec: charStr("hvc1.2.4.L120.B0"), Width: 1920, Height: 1080, PixFmt: "yuv420p10le"},
			Audios:   []videofile.Audio{{Index: 0, Codec: "flac"}},
		}},
		{"h264 baseline 720p, 1.5 Mbps (low bitrate skips tiers)", &videofile.MediaInfo{
			Duration: 600,
			Video:    &videofile.Video{Codec: "h264", MimeCodec: charStr("avc1.42E01E"), Width: 1280, Height: 720, Bitrate: 1_500_000, PixFmt: "yuv420p"},
			Audios:   []videofile.Audio{{Index: 2, Language: charStr("jpn"), Codec: "ac3", Channels: 6}},
		}},
		{"anamorphic 4:3 480p without mime codec", &videofile.MediaInfo{
			Duration: 1300,
			Video:    &videofile.Video{Codec: "mpeg2video", Width: 720, Height: 480, Bitrate: 4_000_000, PixFmt: "yuv420p"},
		}},
		{"audio only", &videofile.MediaInfo{
			Duration: 200,
			Audios:   []videofile.Audio{{Index: 0, Title: charStr("Commentary"), Codec: "mp3", Channels: 1}},
		}},
	}
}

func TestCharacterizationCassette(t *testing.T) {
	var out strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&out, format+"\n", args...) }
	logger := zerolog.Nop()

	w("== qualities")
	for _, s := range []string{"240p", "360p", "480p", "720p", "1080p", "1440p", "4k", "8k", "original", "999p", ""} {
		q, err := QualityFromString(s)
		w("QualityFromString(%q) = %q, err=%v", s, q, err)
	}
	for _, h := range []uint32{0, 100, 240, 300, 480, 719, 720, 1080, 1081, 1440, 2160, 4320, 9000} {
		w("QualityFromHeight(%d) = %q", h, QualityFromHeight(h))
	}
	for _, q := range Qualities() {
		w("%s: height=%d avg=%d max=%d", q, q.Height(), q.AverageBitrate(), q.MaxBitrate())
	}
	// Original has no height or bitrate of its own: asking panics.
	w("original: height panics=%q avg panics=%q max panics=%q",
		charPanic(func() { Original.Height() }), charPanic(func() { Original.AverageBitrate() }), charPanic(func() { Original.MaxBitrate() }))
	for _, q := range []Quality{Original, P480, P720, P1080, P4k} {
		for _, src := range []uint32{0, 1_000_000, 50_000_000} {
			avg, peak := EffectiveBitrate(q, src)
			w("EffectiveBitrate(%s, %d) = %d, %d", q, src, avg, peak)
		}
	}

	w("== audio decisions")
	for _, a := range []videofile.Audio{
		{Codec: "aac", Channels: 2}, {Codec: "aac", Channels: 6}, {Codec: "aac"},
		{Codec: "opus", Channels: 2}, {Codec: "flac", Channels: 8}, {Codec: "ac3"},
	} {
		w("DecideAudioTranscode(%s, %d ch) = %+v", a.Codec, a.Channels, DecideAudioTranscode(&a))
	}

	w("== ladders and master playlists")
	for _, src := range charMediaInfos() {
		ladder := BuildQualityLadder(src.info)
		w("-- %s", src.name)
		for _, e := range ladder {
			w("ladder: %+v", e)
		}
		w("master (no token):\n%s", GenerateMasterPlaylist(src.info, ladder, ""))
		w("master (token):\n%s", GenerateMasterPlaylist(src.info, ladder, "tok"))
	}

	w("== variant playlists")
	for _, c := range []struct {
		name      string
		keyframes []float64
		done      bool
		duration  float64
		token     string
	}{
		{"extraction done", []float64{0, 2.002, 4.004, 6.5, 9.1}, true, 11.25, ""},
		{"extraction running", []float64{0, 2.002, 4.004, 6.5}, false, 30, "tok"},
		{"single keyframe, done", []float64{0}, true, 1.5, ""},
		{"no keyframes, done", nil, true, 10, ""},
	} {
		ki := &KeyframeIndex{Keyframes: c.keyframes, IsDone: c.done}
		w("-- %s:\n%s", c.name, GenerateVariantPlaylist(ki, c.duration, c.token))
	}

	w("== hardware acceleration profiles")
	videos := []videofile.Video{
		{Width: 1920, Height: 1080, PixFmt: "yuv420p"},
		{Width: 1920, Height: 1080, PixFmt: "yuv420p10le"},
		{Width: 1280, Height: 720, PixFmt: "p010le"},
	}
	validCustom := `{"decodeFlags":["-hwaccel","vaapi"],"encodeFlags":["-c:v","h264_vaapi","-qp","20"],"scaleFilter":"format=nv12|vaapi,hwupload,scale_vaapi=%d:%d","noScaleFilter":"format=nv12|vaapi,hwupload","forcedIdr":true}`
	validCustomNoQP := `{"decodeFlags":["-hwaccel","vaapi"],"encodeFlags":["-c:v","h264_vaapi","-preset","fast"],"scaleFilter":"format=nv12|vaapi,hwupload,scale_vaapi=%d:%d","noScaleFilter":"format=nv12|vaapi,hwupload","forcedIdr":true}`
	for _, opts := range []HwAccelOptions{
		{Kind: ""}, {Kind: "cpu", Preset: "slow"}, {Kind: "none"}, {Kind: "vaapi"}, {Kind: "qsv", Preset: "veryfast"},
		{Kind: "intel"}, {Kind: "qsv-low-power"}, {Kind: "intel-lp", Preset: "medium"}, {Kind: "nvidia", Preset: "fast"},
		{Kind: "nvidia", Preset: "slow"}, {Kind: "videotoolbox"}, {Kind: "something-else"}, {Kind: "auto"},
		{Kind: "custom"}, {Kind: "custom", CustomSettings: "{not json"}, {Kind: "custom", CustomSettings: validCustom},
		{Kind: "custom", CustomSettings: validCustomNoQP},
		{Kind: "custom", CustomSettings: `{"encodeFlags":["-c:v","libx264","-i","/etc/passwd"],"scaleFilter":"scale=%d:%d"}`},
	} {
		// A missing ffmpeg: "auto" can't find a hardware encoder, the same on every machine.
		p := BuildHwAccelProfile(opts, "/nonexistent/ffmpeg", &logger)
		js, err := json.Marshal(p)
		require.NoError(t, err)
		w("-- %+v\nprofile: %s\nsummary: %s", opts, js, FormatHwAccelSummary(p))
		for _, v := range videos {
			for _, size := range [][2]int32{{int32(v.Width), int32(v.Height)}, {854, 480}} {
				w("filter %dx%d %s -> %dx%d: %q", v.Width, v.Height, v.PixFmt, size[0], size[1], BuildVideoFilter(&p, &v, size[0], size[1]))
			}
		}
	}
	fallback, err := json.Marshal(FallbackToCPU("veryslow"))
	require.NoError(t, err)
	w("FallbackToCPU(veryslow) = %s", fallback)

	w("== custom profile checks")
	for _, p := range []HwAccelProfile{
		{EncodeFlags: []string{"-c:v", "h264_nvenc", "-preset", "p4"}, ScaleFilter: "scale=%d:%d"},
		{EncodeFlags: []string{"-c:v", "h264_nvenc", "-preset"}, ScaleFilter: "scale=%d:%d"},
		{EncodeFlags: []string{"-c:v", "h264; rm -rf /"}, ScaleFilter: "scale=%d:%d"},
		{EncodeFlags: []string{"-f", "null"}, ScaleFilter: "scale=%d:%d"},
		{DecodeFlags: []string{"-hwaccel_device", "/dev/dri/renderD129"}, ScaleFilter: "scale=%d:%d"},
		{DecodeFlags: []string{"-hwaccel_device", "/tmp/x"}, ScaleFilter: "scale=%d:%d"},
		{ScaleFilter: "scale=%s:%d"},
		{ScaleFilter: "movie=/etc/passwd,scale=%d:%d"},
		{ScaleFilter: "format=nv12,hwupload,scale_cuda=%[1]d:%[2]d"},
		{ScaleFilter: "drawtext=text=x,scale=%d:%d"},
		{ScaleFilter: "scale=%d:%d", NoScaleFilter: "format=yuv420p"},
	} {
		w("validateCustomProfile(%+v) = %v", p, validateCustomProfile(&p))
	}

	w("== failure detection")
	for _, s := range []string{
		"", "Error while opening encoder: vaapi device creation failed", "Device creation failed: -12",
		"[h264_nvenc] No capable devices found", "Conversion failed!", "warning: hwaccel slow",
		"Error: CUDA_ERROR_NO_DEVICE", "qsv initialization failed",
	} {
		w("DetectHwAccelFailure(%q) = %v", s, DetectHwAccelFailure(s))
	}

	w("== parsers")
	for _, s := range []string{"segment-0.ts", "segment-42.ts", "segment-.ts", "seg-1.ts", "segment-7"} {
		n, err := ParseSegment(s)
		w("ParseSegment(%q) = %d, err=%v", s, n, err)
	}
	w("toSegmentStr = %q", toSegmentStr([]float64{0, 2.002, 4.0040001, 1e3}))
	for _, n := range []int32{0, 1, 2, 853, 854, 855, -3} {
		w("closestEven(%d) = %d", n, closestEven(n))
	}

	checkGolden(t, "cassette_characterization.golden", out.String())
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, []byte(got), 0o644))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, string(want), got, "the transcoder's output changed (golden file %s)", path)
}
