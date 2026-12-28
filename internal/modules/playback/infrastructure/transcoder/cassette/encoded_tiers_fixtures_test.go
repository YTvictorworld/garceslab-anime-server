package cassette

// The converted path with a real encoder on the generated test videos (plan #100, step 12): each
// file behind a fake debrid server, read through the loopback source, converted to its tiers on
// fixed 4 s segments. CI runs it with libx264 (the CPU encoder, CI and development only); the
// same checks run with NVENC on the GPU machine (encoded_tiers_nvenc_test.go).
//
//	MEDIA_FIXTURES=1 go test ./internal/modules/playback/infrastructure/transcoder/cassette -run TestEncodedTiers -v

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"seanime/internal/modules/playback/domain"
	"seanime/internal/modules/playback/infrastructure/loopback"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// convertEverything is a device that plays only H.264 8-bit from HLS: every test video is
// converted when it asks for a lower quality or Auto.
func convertEverything() domain.ClientProfile {
	return domain.ClientProfile{
		Preset:    domain.PresetBrowser,
		Video:     []domain.VideoSupport{{Codec: domain.VideoH264, MaxBitDepth: 8, Profiles: []domain.VideoProfile{domain.ProfileH264Main, domain.ProfileH264High}}},
		Audio:     []domain.AudioSupport{{Codec: domain.AudioAAC, MaxChannels: 2}},
		HLS:       domain.HLSMSE,
		Subtitles: domain.SubtitleSupport{Text: true, ASS: true, Image: true},
	}
}

type probedVideo struct {
	Codec   string `json:"codec_name"`
	Profile string `json:"profile"`
	PixFmt  string `json:"pix_fmt"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
}

func probeVideo(t *testing.T, path string) probedVideo {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries",
		"stream=codec_name,profile,pix_fmt,width,height", "-of", "json", path).Output()
	require.NoError(t, err, path)
	var p struct {
		Streams []probedVideo `json:"streams"`
	}
	require.NoError(t, json.Unmarshal(out, &p))
	require.NotEmpty(t, p.Streams)
	return p.Streams[0]
}

// firstFrameIsKey reports whether the segment's first video frame is a keyframe.
func firstFrameIsKey(t *testing.T, path string) bool {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "packet=flags",
		"-read_intervals", "%+#1", "-of", "csv=p=0", path).Output()
	require.NoError(t, err)
	return strings.HasPrefix(strings.TrimSpace(string(out)), "K")
}

// runEncodedTiers converts every listed test video with enc and checks each tier's segments.
func runEncodedTiers(t *testing.T, enc VideoEncoder) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	root := fixturesModuleRoot(t)
	dir := t.TempDir()
	out, err := exec.Command(filepath.Join(root, "scripts/fixtures/make-transcode-fixtures.sh"), dir).CombinedOutput()
	require.NoError(t, err, "script output:\n%s", out)
	debrid := newCountingFileServer(t, dir)
	logger := zerolog.Nop()
	lb, err := loopback.New(&logger, loopback.Options{CacheDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = lb.Close() })
	ffmpeg, _ := exec.LookPath("ffmpeg")
	ffprobe, _ := exec.LookPath("ffprobe")
	c, err := New(&NewCassetteOptions{Logger: &logger, HwAccelKind: "cpu", TempOutDir: t.TempDir(), FfmpegPath: ffmpeg, FfprobePath: ffprobe})
	require.NoError(t, err)
	t.Cleanup(c.Destroy)

	for _, name := range []string{"h264-aac.mkv", "hi10p-flac51.mkv", "hevc10-opus.mkv", "h264-aac-sparse-cues.mkv", "h264-aac-no-cues.mkv"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name)
			src := describeFixture(t, path)
			// Auto converting every tier: the original stalled (with the bandwidth unknown, Auto
			// would play the original copied first).
			d, err := domain.DecidePath(src, convertEverything(), domain.Request{Quality: domain.QualityAuto, OriginalStalled: true})
			require.NoError(t, err)
			require.Equal(t, domain.PathFull, d.Path)
			key := SessionKey("enc-" + strings.NewReplacer(".", "-").Replace(name))
			input, err := lb.Register(string(key), loopback.NewHTTPUpstream(debrid.srv.URL+"/"+name+"?token=FAKE-DEBRID-TOKEN", nil, nil))
			require.NoError(t, err)
			defer lb.Unregister(string(key))
			cs, err := EncodeSource(key, input, src, d, enc, nil)
			if name == "h264-aac-no-cues.mkv" {
				// Written to a pipe: no Cues and no duration in its header.
				require.ErrorIs(t, err, ErrUnknownDuration)
				return
			}
			require.NoError(t, err)
			defer c.CloseSession(key)
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			defer cancel()
			for _, tier := range cs.Encode.Tiers {
				for _, seg := range []int32{0, 1} { // from the start, and from 4 s on its own
					p, err := c.SessionVideoSegment(ctx, cs, tier.Quality, seg, "client")
					require.NoError(t, err, "%s segment %d", tier.Quality, seg)
					v := probeVideo(t, p)
					require.Equal(t, "h264", v.Codec)
					require.Equal(t, "yuv420p", v.PixFmt, "8-bit H.264 whatever the source")
					require.Equal(t, tier.Width, v.Width, tier.Quality)
					require.Equal(t, tier.Height, v.Height, tier.Quality)
					require.True(t, firstFrameIsKey(t, p), "%s segment %d starts on a keyframe", tier.Quality, seg)
				}
			}
			idx, err := c.SessionVideoIndex(ctx, cs, cs.Encode.Tiers[0].Quality, "")
			require.NoError(t, err)
			require.Contains(t, idx, "#EXTINF:4.000000\nsegment-0.ts")
			a, err := c.SessionAudioSegment(ctx, cs, 0, 0, "client")
			require.NoError(t, err)
			require.FileExists(t, a)
			t.Logf("%s: tiers %v", name, tierNames(cs.Encode.Tiers))
		})
	}
}

func tierNames(ts []EncodeTier) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = string(t.Quality) + "@" + strconv.Itoa(t.Width) + "x" + strconv.Itoa(t.Height)
	}
	return out
}

func TestEncodedTiers_GeneratedFixtures(t *testing.T) {
	if os.Getenv("MEDIA_FIXTURES") != "1" {
		t.Skip("set MEDIA_FIXTURES=1 to run the converted path with ffmpeg on the test videos")
	}
	runEncodedTiers(t, X264())
}
