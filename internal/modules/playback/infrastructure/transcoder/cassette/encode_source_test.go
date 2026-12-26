package cassette

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"seanime/internal/modules/playback/domain"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func fullDecision() domain.Decision {
	return domain.Decision{Path: domain.PathFull, Quality: domain.QualityAuto,
		Video: domain.VideoPlan{Action: domain.ActionEncode, Codec: domain.VideoH264, Tiers: []domain.Tier{
			{Quality: domain.Quality1080p, Width: 1920, Height: 1080, VideoKbps: 6000, MaxKbps: 6600},
			{Quality: domain.Quality720p, Width: 1280, Height: 720, VideoKbps: 3000, MaxKbps: 3300},
			{Quality: domain.Quality480p, Width: 854, Height: 480, VideoKbps: 1200, MaxKbps: 1400},
		}},
		Audio: domain.AudioPlan{Action: domain.ActionEncode, Track: 2, Codec: domain.AudioAAC, Channels: 2, BitrateKbps: 128}}
}

func TestEncodeSource(t *testing.T) {
	src := copyTestSource()
	src.Video = &domain.VideoStream{Track: 1, Codec: domain.VideoHEVC, Profile: domain.ProfileHEVCMain10, BitDepth: 10, Width: 1920, Height: 800}
	src.Duration = 10 * time.Second
	src.Seek = domain.SeekIndex{} // no index needed
	cs, err := EncodeSource("sess-0", "http://127.0.0.1:1/source/sess?k=x", src, fullDecision(), NVENC(), nil)
	require.NoError(t, err)
	require.Equal(t, []float64{0, 4, 8}, cs.Keyframes, "fixed 4 s segments")
	require.True(t, cs.Remote)
	require.Equal(t, EncodeInput{Codec: "hevc", BitDepth: 10, Width: 1920, Height: 800}, cs.Encode.Input)
	require.Equal(t, []EncodeTier{
		{Quality: P1080, Width: 1920, Height: 800, VideoKbps: 6000, MaxKbps: 6600},
		{Quality: P720, Width: 1280, Height: 532, VideoKbps: 3000, MaxKbps: 3300},
		{Quality: P480, Width: 854, Height: 356, VideoKbps: 1200, MaxKbps: 1400},
	}, cs.Encode.Tiers, "fitted to the source's shape")
	require.Equal(t, map[int32]AudioTranscodeDecision{0: {Codec: "aac", Bitrate: "128k", Channels: "2"}}, cs.Encode.Audio)

	master := GenerateMasterPlaylist(cs.MediaInfo, ladderFor(cs), "tok")
	require.Contains(t, master, "AVERAGE-BANDWIDTH=3000000,BANDWIDTH=3300000,RESOLUTION=1280x532,CODECS=\"avc1.640028,mp4a.40.2\"")
	require.Contains(t, master, "./720p/index.m3u8?token=tok")
	require.NotContains(t, master, "original")

	_, err = EncodeSource("sess", "x", src, domain.Decision{Path: domain.PathRemux}, NVENC(), nil)
	require.ErrorIs(t, err, ErrNotAConvertedPath)
	_, err = EncodeSource("../x", "x", src, fullDecision(), NVENC(), nil)
	require.ErrorIs(t, err, ErrBadSessionKey)
}

// A converted session's ffmpeg gets its encoder's decode options before -i and its tier's
// output, and the budget's check runs before each one starts: when it refuses, no ffmpeg starts.
func TestEncodedSessionRunsTheEncodersCommand(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	ffmpeg := writeScript(t, "ffmpeg", `printf '%s\n' "$@" >> '`+argsFile+`'
out=""; start=0; prev=""
for a in "$@"; do
	if [ "$prev" = "-segment_start_number" ]; then start=$a; fi
	prev=$a; out=$a
done
f=$(printf "$out" "$start"); : > "$f"; echo "${f##*/}"
read -r _ || true`)
	c := newTestCassette(t, ffmpeg, writeScript(t, "ffprobe", "exit 1"))
	src := copyTestSource()
	src.Video = &domain.VideoStream{Track: 1, Codec: domain.VideoH264, BitDepth: 10, Width: 1920, Height: 1080}
	src.Duration = 12 * time.Second
	var checks atomic.Int32
	refuse := atomic.Bool{}
	gate := func(context.Context) error {
		checks.Add(1)
		if refuse.Load() {
			return errors.New("not enough video memory")
		}
		return nil
	}
	cs, err := EncodeSource("sess-enc", "http://127.0.0.1:43999/source/sess-enc?k=FAKE", src, fullDecision(), NVENC(), gate)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err = c.SessionVideoSegment(ctx, cs, P720, 0, "client")
	require.NoError(t, err)
	b, err := os.ReadFile(argsFile)
	require.NoError(t, err)
	args := strings.Split(strings.TrimSpace(string(b)), "\n")
	i := indexOf(args, "-i")
	require.Greater(t, i, 0)
	before, after := strings.Join(args[:i], " "), strings.Join(args[i:], " ")
	require.NotContains(t, before, "-hwaccel", "Hi10p is decoded on the CPU")
	require.Contains(t, before, "-protocol_whitelist http,tcp")
	require.Contains(t, after, "-vf format=nv12,hwupload_cuda,scale_cuda=1280:720 -c:v h264_nvenc")
	require.Contains(t, after, "-force_key_frames expr:gte(t,n_forced*4)")
	require.NotContains(t, after, "libx264")
	require.EqualValues(t, 1, checks.Load(), "the budget's check ran before the ffmpeg")

	_, err = c.SessionVideoSegment(ctx, cs, "1440p", 0, "client")
	require.Error(t, err, "a quality the session doesn't have")

	refuse.Store(true)
	require.NoError(t, os.WriteFile(argsFile, nil, 0o644))
	short, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	_, err = c.SessionVideoSegment(short, cs, P480, 0, "client")
	require.Error(t, err)
	b, _ = os.ReadFile(argsFile)
	require.Empty(t, strings.TrimSpace(string(b)), "no ffmpeg started")
}

// Without a GPU encoder the local files' transcoder never encodes on the CPU: it offers only the
// original copied as it is, and a lower quality is refused (plan #100 §4.5).
func TestLocalTranscoderNeverEncodesOnTheCPU(t *testing.T) {
	t.Setenv(EnvVideoEncoder, "") // a GARCESLAB_VIDEO_ENCODER=x264 in the shell would allow it
	logger := zerolog.Nop()
	c, err := New(&NewCassetteOptions{Logger: &logger, HwAccelKind: "cpu", TempOutDir: t.TempDir(),
		FfmpegPath: wholeFileFfmpeg(t), FfprobePath: writeScript(t, "ffprobe", sixKeyframes)})
	require.NoError(t, err)
	t.Cleanup(c.Destroy)
	src := FileSource("/media/local.mkv", "local-nocpu", charMediaInfos()[0].info)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	master, err := c.SessionMaster(ctx, src, "client", "")
	require.NoError(t, err)
	require.Contains(t, master, "./original/index.m3u8")
	require.NotContains(t, master, "480p")
	_, err = c.SessionVideoSegment(ctx, src, P480, 0, "client")
	require.ErrorIs(t, err, ErrCPUEncodingDisabled)
	_, err = c.SessionVideoSegment(ctx, src, Original, 0, "client")
	require.NoError(t, err, "the original is copied")

	require.True(t, cpuEncodes(HwAccelProfile{Name: "custom", EncodeFlags: []string{"-c:v", "libx264"}}))
	require.False(t, cpuEncodes(HwAccelProfile{Name: "nvidia", EncodeFlags: []string{"-c:v", "h264_nvenc"}}))
}
