package cassette

import (
	"context"
	"strings"
	"testing"
	"time"

	"seanime/internal/modules/playback/domain"

	"github.com/stretchr/testify/require"
)

func copyTestSource() domain.Source {
	return domain.Source{
		Container:   domain.ContainerMatroska,
		Duration:    6 * time.Second,
		BitrateKbps: 1200,
		Video: &domain.VideoStream{Track: 1, Codec: domain.VideoH264, Profile: domain.ProfileH264High, BitDepth: 8,
			Width: 1920, Height: 1080, CodecString: "avc1.640028"},
		Audio: []domain.AudioStream{
			{Track: 2, Codec: domain.AudioDTS, Channels: 6, Language: "jpn", Default: true},
			{Track: 3, Codec: domain.AudioAAC, Channels: 2, Language: "eng", Name: "English"},
		},
		Seek: domain.SeekIndex{VideoKeyframes: true, VideoCues: 3, LongestVideoGap: 2 * time.Second,
			VideoCueTimes: []time.Duration{0, 2 * time.Second, 4 * time.Second}},
	}
}

func TestCopySource(t *testing.T) {
	src := copyTestSource()
	d := domain.Decision{Path: domain.PathAudio, Video: domain.VideoPlan{Action: domain.ActionCopy},
		Audio: domain.AudioPlan{Action: domain.ActionEncode, Track: 2, Codec: domain.AudioAAC, Channels: 6, BitrateKbps: 384}}
	cs, err := CopySource("session-1", "http://127.0.0.1:1/source/session-1?k=x", src, d)
	require.NoError(t, err)
	require.Equal(t, SessionKey("session-1"), cs.Key)
	require.Equal(t, "session-1", cs.Hash, "the session's own folder")
	require.True(t, cs.Remote)
	require.Equal(t, []float64{0, 2, 4}, cs.Keyframes)
	require.Equal(t, map[int32]AudioTranscodeDecision{0: {Codec: "aac", Bitrate: "384k", Channels: "6"}}, cs.Copy.Audio)

	info := cs.MediaInfo
	require.Equal(t, float32(6), info.Duration)
	require.Equal(t, "h264", info.Video.Codec)
	require.Equal(t, "avc1.640028", *info.Video.MimeCodec)
	require.Equal(t, uint32(1_200_000), info.Video.Bitrate)
	require.Equal(t, "yuv420p", info.Video.PixFmt)
	require.Len(t, info.Audios, 2)
	require.Equal(t, uint32(1), info.Audios[1].Index, "the audio index is the position among the audio tracks")
	require.Equal(t, "English", *info.Audios[1].Title)
	require.Nil(t, info.Audios[0].Title)
	require.Equal(t, []QualityLadderEntry{{Quality: Original, Width: 1920, Height: 1080, OriginalCanTransmux: true}}, ladderFor(cs))

	// The second audio track copied.
	d = domain.Decision{Path: domain.PathRemux, Audio: domain.AudioPlan{Action: domain.ActionCopy, Track: 3, Codec: domain.AudioAAC, Channels: 2}}
	cs, err = CopySource("s2", "http://x", src, d)
	require.NoError(t, err)
	require.Equal(t, map[int32]AudioTranscodeDecision{1: {Copy: true, Codec: "copy", Channels: "2"}}, cs.Copy.Audio)

	// A file without audio.
	noAudio := src
	noAudio.Audio = nil
	cs, err = CopySource("s3", "http://x", noAudio, domain.Decision{Path: domain.PathRemux, Audio: domain.AudioPlan{Action: domain.ActionNone}})
	require.NoError(t, err)
	require.Empty(t, cs.Copy.Audio)

	// A first cue after the start still begins the first segment at 0.
	late := src
	late.Seek.VideoCueTimes = []time.Duration{500 * time.Millisecond, 2 * time.Second}
	cs, err = CopySource("s4", "http://x", late, d)
	require.NoError(t, err)
	require.Equal(t, []float64{0, 0.5, 2}, cs.Keyframes)

	// 10-bit video: the pixel format says so.
	hi10 := src
	v := *src.Video
	v.BitDepth = 10
	hi10.Video = &v
	require.Equal(t, "yuv420p10le", MediaInfoFromSource(hi10).Video.PixFmt)
}

func TestCopySource_Refused(t *testing.T) {
	src := copyTestSource()
	_, err := CopySource("s", "http://x", src, domain.Decision{Path: domain.PathFull})
	require.ErrorIs(t, err, ErrNotACopyPath)
	_, err = CopySource("s", "http://x", src, domain.Decision{Path: domain.PathDirect})
	require.ErrorIs(t, err, ErrNotACopyPath)

	sparse := src
	sparse.Seek = domain.SeekIndex{VideoCues: 2, LongestVideoGap: 20 * time.Second, VideoCueTimes: []time.Duration{0, 20 * time.Second}}
	_, err = CopySource("s", "http://x", sparse, domain.Decision{Path: domain.PathRemux})
	require.ErrorIs(t, err, ErrNoCueKeyframes)

	_, err = CopySource("s", "http://x", src, domain.Decision{Path: domain.PathRemux, Audio: domain.AudioPlan{Action: domain.ActionCopy, Track: 9}})
	require.ErrorIs(t, err, domain.ErrUnknownAudioTrack)

	for _, key := range []SessionKey{"", "../x", "a/b", "a b", SessionKey(strings.Repeat("a", 65))} {
		_, err = CopySource(key, "http://x", src, domain.Decision{Path: domain.PathRemux})
		require.ErrorIs(t, err, ErrBadSessionKey, string(key))
	}

	noVideo := src
	noVideo.Video = nil
	_, err = CopySource("s", "http://x", noVideo, domain.Decision{Path: domain.PathRemux})
	require.ErrorIs(t, err, domain.ErrNoVideo)
}

// A copy session has only the original quality, copied, and no ffprobe runs for its keyframes.
func TestCopySession_KnownKeyframesAndOneQuality(t *testing.T) {
	ffprobeRan := t.TempDir() + "/ffprobe-ran"
	ffprobe := writeScript(t, "ffprobe", `touch '`+ffprobeRan+`'; exit 1`)
	c := newTestCassette(t, wholeFileFfmpeg(t), ffprobe)
	d := domain.Decision{Path: domain.PathRemux, Audio: domain.AudioPlan{Action: domain.ActionCopy, Track: 3, Channels: 2}}
	src := copyTestSource()
	src.Seek.VideoCueTimes = []time.Duration{0, 2 * time.Second, 4 * time.Second, 6 * time.Second, 8 * time.Second, 10 * time.Second}
	src.Duration = 12 * time.Second
	cs, err := CopySource("copy-1", "http://127.0.0.1:1/source/copy-1?k=x", src, d)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	path, err := c.SessionVideoSegment(ctx, cs, Original, 0, "client")
	require.NoError(t, err)
	require.FileExists(t, path)
	_, err = c.SessionVideoSegment(t.Context(), cs, P480, 0, "client")
	require.ErrorContains(t, err, "only has the original quality")
	index, err := c.SessionVideoIndex(t.Context(), cs, Original, "")
	require.NoError(t, err)
	require.Contains(t, index, "#EXT-X-ENDLIST")
	require.NoFileExists(t, ffprobeRan, "ffprobe read the file for keyframes the Cues already gave")
}
