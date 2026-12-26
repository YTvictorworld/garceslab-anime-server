package mkvparser

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"seanime/internal/modules/playback/domain"
	"seanime/internal/util"

	"github.com/stretchr/testify/require"
)

// describeFile parses a Matroska file's header and builds its source description, as the
// playback decision will (plan #100, §3.2).
func describeFile(t *testing.T, path string) domain.Source {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	st, err := f.Stat()
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	md := NewMetadataParser(f, util.NewLogger()).GetMetadata(ctx)
	require.NoError(t, md.Error)
	return domain.DescribeSource(SourceHeader(md, st.Size()))
}

// The repository's committed Matroska files (ffprobe: H.264 "High 4:4:4 Predictive", yuv444p,
// AAC mono, ASS and SRT subtitles, mkvmerge Cues for the video and the subtitle tracks).
func TestSourceHeader_CommittedFixtures(t *testing.T) {
	root := moduleRoot(t)

	s := describeFile(t, filepath.Join(root, "internal/e2e/phase2/fixture/sample.mkv"))
	require.Equal(t, domain.ContainerMatroska, s.Container)
	require.Equal(t, int64(366782), s.SizeBytes)
	require.Equal(t, 60023*time.Millisecond, s.Duration)
	require.Equal(t, 48, s.BitrateKbps)
	require.Equal(t, int64(1), s.Video.Track)
	require.Equal(t, domain.VideoH264, s.Video.Codec)
	require.Equal(t, domain.ProfileH264High444, s.Video.Profile)
	require.Equal(t, 8, s.Video.BitDepth)
	require.Equal(t, [2]int{160, 90}, [2]int{s.Video.Width, s.Video.Height})
	require.InDelta(t, 12, s.Video.FrameRate, 0.001)
	require.Equal(t, []domain.AudioStream{
		{Track: 2, Codec: domain.AudioAAC, Channels: 1, Language: "jpn", Name: "Japanese", Default: true},
		{Track: 3, Codec: domain.AudioAAC, Channels: 1, Language: "eng", Name: "English", Default: true},
	}, s.Audio)
	require.Equal(t, []domain.SubtitleStream{
		{Track: 4, Kind: domain.SubtitleASS, CodecID: "S_TEXT/ASS", Language: "es", Name: "Español (ASS)", Default: true},
		{Track: 5, Kind: domain.SubtitleText, CodecID: "S_TEXT/UTF8", Language: "en", Name: "English (SRT)", Default: true},
	}, s.Subtitles)
	require.Len(t, s.Seek.VideoCueTimes, 30)
	require.Equal(t, 58*time.Second, s.Seek.VideoCueTimes[29], "a cue every 2 s")
	s.Seek.VideoCueTimes = nil
	require.Equal(t, domain.SeekIndex{VideoKeyframes: true, VideoCues: 30, LongestVideoGap: 2023 * time.Millisecond,
		SubtitleTracks: []int64{4, 5}}, s.Seek)

	for _, rel := range characterizationFixtures {
		t.Run(rel, func(t *testing.T) {
			s := describeFile(t, filepath.Join(root, rel))
			require.NotNil(t, s.Video)
			require.Equal(t, domain.ProfileH264High444, s.Video.Profile)
			require.Equal(t, 8, s.Video.BitDepth)
			require.True(t, s.Seek.VideoKeyframes)
			require.NotEmpty(t, s.Audio)
			require.NotEmpty(t, s.Subtitles)
			require.Len(t, s.Seek.SubtitleTracks, len(s.Subtitles), "mkvmerge indexed every subtitle track")
		})
	}
}

func TestSourceHeader_Mapping(t *testing.T) {
	md := &Metadata{
		Duration: 1.5,
		Tracks: []*TrackInfo{
			{Number: 1, Type: TrackTypeVideo, CodecID: "V_AV1", CodecPrivate: "\x81\x08\x4c\x00",
				Video: &VideoTrack{PixelWidth: 1920, PixelHeight: 1080}, ParserDefaultDuration: 40_000_000},
			{Number: 2, Type: TrackTypeAudio, CodecID: "A_EAC3", Language: "und", LanguageIETF: "ja",
				Audio: &AudioTrack{Channels: 6}},
			{Number: 3, Type: TrackTypeSubtitle, CodecID: "S_VOBSUB", Language: "und", Forced: true},
			{Number: 4, Type: TrackTypeLogo, CodecID: "X"},
		},
		Cues: []*CueInfo{{Time: 0, Track: 1}, {Time: 1_000_000_000, Position: 99, Track: 3}},
	}
	h := SourceHeader(md, 1234)
	require.Equal(t, domain.SourceHeader{
		Container: domain.ContainerMatroska,
		Duration:  1500 * time.Millisecond,
		SizeBytes: 1234,
		Tracks: []domain.HeaderTrack{
			{Number: 1, Type: domain.HeaderTrackVideo, CodecID: "V_AV1", CodecPrivate: []byte{0x81, 0x08, 0x4c, 0x00},
				Width: 1920, Height: 1080, DefaultDuration: 40 * time.Millisecond},
			{Number: 2, Type: domain.HeaderTrackAudio, CodecID: "A_EAC3", Language: "ja", Channels: 6},
			{Number: 3, Type: domain.HeaderTrackSubtitle, CodecID: "S_VOBSUB", Forced: true},
			{Number: 4, Type: domain.HeaderTrackOther, CodecID: "X"},
		},
		Cues: []domain.HeaderCue{{Time: 0, Track: 1}, {Time: time.Second, Track: 3}},
	}, h)

	s := domain.DescribeSource(h)
	require.Equal(t, domain.ProfileAV1Main, s.Video.Profile)
	require.Equal(t, 10, s.Video.BitDepth)
	require.InDelta(t, 25, s.Video.FrameRate, 0.001)

	require.Equal(t, domain.SourceHeader{Container: domain.ContainerMatroska, SizeBytes: 5}, SourceHeader(nil, 5))
}
