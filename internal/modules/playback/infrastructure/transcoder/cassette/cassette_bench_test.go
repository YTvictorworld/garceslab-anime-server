package cassette

// Benchmarks of the transcoder's request paths that don't run ffmpeg (refactor step S-15 (d)
// compares them before and after the move): the playlists the player asks for on every refresh,
// the quality ladder and building a custom hardware profile (it checks every flag).

import (
	"testing"

	"github.com/rs/zerolog"
)

func BenchmarkGenerateVariantPlaylist(b *testing.B) {
	keyframes := make([]float64, 720) // a 24-minute episode, a keyframe every 2 s
	for i := range keyframes {
		keyframes[i] = float64(i) * 2.002
	}
	ki := &KeyframeIndex{Keyframes: keyframes, IsDone: true}
	b.ReportAllocs()
	for b.Loop() {
		_ = GenerateVariantPlaylist(ki, 1441.5, "token")
	}
}

func BenchmarkMasterPlaylistAndLadder(b *testing.B) {
	info := charMediaInfos()[0].info
	b.ReportAllocs()
	for b.Loop() {
		_ = GenerateMasterPlaylist(info, BuildQualityLadder(info), "token")
	}
}

func BenchmarkBuildHwAccelProfileCustom(b *testing.B) {
	logger := zerolog.Nop()
	opts := HwAccelOptions{Kind: "custom", CustomSettings: `{"decodeFlags":["-hwaccel","vaapi","-hwaccel_output_format","vaapi","-hwaccel_device","/dev/dri/renderD128"],"encodeFlags":["-c:v","h264_vaapi","-qp","20","-bf","0"],"scaleFilter":"format=nv12|vaapi,hwupload,scale_vaapi=%d:%d","noScaleFilter":"format=nv12|vaapi,hwupload","forcedIdr":true}`}
	b.ReportAllocs()
	for b.Loop() {
		_ = BuildHwAccelProfile(opts, "ffmpeg", &logger)
	}
}
