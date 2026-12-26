package domain

import (
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	require.NoError(t, err)
	return b
}

// cuesEvery indexes track every step from 0 to end (exclusive).
func cuesEvery(track int64, step, end time.Duration) []HeaderCue {
	var out []HeaderCue
	for at := time.Duration(0); at < end; at += step {
		out = append(out, HeaderCue{Time: at, Track: track})
	}
	return out
}

func TestDescribeSource_Hi10pRelease(t *testing.T) {
	hi10p := mustHex(t, "016e000dffe10019676e000da6cd94141fb011000003000100000300300f14299601000668ebe3cb22c0fdfafa00")
	h := SourceHeader{
		Container: ContainerMatroska,
		Duration:  24 * time.Minute,
		SizeBytes: 1_584_000_000, // 8.8 Mbps over 24 min
		Tracks: []HeaderTrack{
			{Number: 1, Type: HeaderTrackVideo, CodecID: "V_MPEG4/ISO/AVC", CodecPrivate: hi10p, Width: 1920, Height: 1080,
				DefaultDuration: 41_708_333, Default: true},
			{Number: 2, Type: HeaderTrackAudio, CodecID: "A_FLAC", Channels: 6, Language: "jpn", Default: true},
			{Number: 3, Type: HeaderTrackAudio, CodecID: "A_DTS", Channels: 6, Language: "eng", Name: "English"},
			{Number: 4, Type: HeaderTrackSubtitle, CodecID: "S_TEXT/ASS", Language: "eng", Name: "Full", Default: true},
			{Number: 5, Type: HeaderTrackSubtitle, CodecID: "S_TEXT/UTF8", Language: "spa", Forced: true},
			{Number: 6, Type: HeaderTrackSubtitle, CodecID: "S_HDMV/PGS", Language: "eng"},
			{Number: 7, Type: HeaderTrackOther, CodecID: "B_VOBBTN"},
		},
		Cues: append(cuesEvery(1, 5*time.Second, 24*time.Minute), HeaderCue{Time: time.Minute, Track: 6}),
	}
	s := DescribeSource(h)

	require.Equal(t, ContainerMatroska, s.Container)
	require.Equal(t, 8800, s.BitrateKbps)
	require.Equal(t, &VideoStream{Track: 1, Codec: VideoH264, Profile: ProfileH264High10, BitDepth: 10,
		Width: 1920, Height: 1080, FrameRate: s.Video.FrameRate, CodecString: "avc1.6e000d"}, s.Video)
	require.InDelta(t, 23.976, s.Video.FrameRate, 0.001)
	require.Equal(t, []AudioStream{
		{Track: 2, Codec: AudioFLAC, Channels: 6, Language: "jpn", Default: true},
		{Track: 3, Codec: AudioDTS, Channels: 6, Language: "eng", Name: "English"},
	}, s.Audio)
	require.Equal(t, []SubtitleStream{
		{Track: 4, Kind: SubtitleASS, CodecID: "S_TEXT/ASS", Language: "eng", Name: "Full", Default: true},
		{Track: 5, Kind: SubtitleText, CodecID: "S_TEXT/UTF8", Language: "spa", Forced: true},
		{Track: 6, Kind: SubtitleImage, CodecID: "S_HDMV/PGS", Language: "eng"},
	}, s.Subtitles)
	requireCueTimes(t, s.Seek)
	require.Equal(t, 5*time.Second, s.Seek.VideoCueTimes[1])
	s.Seek.VideoCueTimes = nil
	require.Equal(t, SeekIndex{VideoKeyframes: true, VideoCues: 288, LongestVideoGap: 5 * time.Second,
		SubtitleTracks: []int64{6}}, s.Seek)

	a, ok := s.DefaultAudio()
	require.True(t, ok)
	require.Equal(t, int64(2), a.Track)
	_, ok = s.AudioTrack(3)
	require.True(t, ok)
	_, ok = s.AudioTrack(4)
	require.False(t, ok, "track 4 is a subtitle track")
	st, ok := s.SubtitleTrack(6)
	require.True(t, ok)
	require.Equal(t, SubtitleImage, st.Kind)
}

func TestDescribeSource_SeekIndex(t *testing.T) {
	video := HeaderTrack{Number: 1, Type: HeaderTrackVideo, CodecID: "V_MPEGH/ISO/HEVC"}
	sub := HeaderTrack{Number: 3, Type: HeaderTrackSubtitle, CodecID: "S_HDMV/PGS"}
	cases := []struct {
		name     string
		duration time.Duration
		cues     []HeaderCue
		want     SeekIndex
	}{
		{"no cues", time.Minute, nil, SeekIndex{}},
		{"a cue every 2 s", time.Minute, cuesEvery(1, 2*time.Second, time.Minute),
			SeekIndex{VideoKeyframes: true, VideoCues: 30, LongestVideoGap: 2 * time.Second}},
		{"exactly 10 s apart", time.Minute, cuesEvery(1, 10*time.Second, time.Minute),
			SeekIndex{VideoKeyframes: true, VideoCues: 6, LongestVideoGap: 10 * time.Second}},
		{"x264's default: 250 frames at 23.976 fps", 10 * time.Minute, cuesEvery(1, 10427*time.Millisecond, 10*time.Minute),
			SeekIndex{VideoKeyframes: true, VideoCues: 58, LongestVideoGap: 10427 * time.Millisecond}},
		{"exactly 15 s apart", time.Minute, cuesEvery(1, 15*time.Second, time.Minute),
			SeekIndex{VideoKeyframes: true, VideoCues: 4, LongestVideoGap: 15 * time.Second}},
		{"sparse: 20 s apart", time.Minute, cuesEvery(1, 20*time.Second, time.Minute),
			SeekIndex{VideoCues: 3, LongestVideoGap: 20 * time.Second}},
		{"the index stops half way", 2 * time.Minute, cuesEvery(1, 2*time.Second, time.Minute),
			SeekIndex{VideoCues: 30, LongestVideoGap: 62 * time.Second}},
		{"the first cue is late", time.Minute, []HeaderCue{{Time: 15 * time.Second, Track: 1}, {Time: 20 * time.Second, Track: 1}},
			SeekIndex{VideoCues: 2, LongestVideoGap: 40 * time.Second}},
		{"unknown duration: the end isn't counted", 0, cuesEvery(1, 2*time.Second, 10*time.Second),
			SeekIndex{VideoKeyframes: true, VideoCues: 5, LongestVideoGap: 2 * time.Second}},
		{"cues without a track are the video's", time.Minute, cuesEvery(0, 5*time.Second, time.Minute),
			SeekIndex{VideoKeyframes: true, VideoCues: 12, LongestVideoGap: 5 * time.Second}},
		{"unsorted cues", 6 * time.Second, []HeaderCue{{Time: 4 * time.Second, Track: 1}, {Time: 0, Track: 1}, {Time: 2 * time.Second, Track: 1}},
			SeekIndex{VideoKeyframes: true, VideoCues: 3, LongestVideoGap: 2 * time.Second}},
		{"only the subtitle track is indexed", time.Minute, cuesEvery(3, 5*time.Second, time.Minute),
			SeekIndex{SubtitleTracks: []int64{3}}},
		{"an audio track's cues don't count", time.Minute, cuesEvery(2, 2*time.Second, time.Minute), SeekIndex{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := DescribeSource(SourceHeader{
				Duration: c.duration,
				Tracks:   []HeaderTrack{video, {Number: 2, Type: HeaderTrackAudio, CodecID: "A_AAC"}, sub},
				Cues:     c.cues,
			})
			requireCueTimes(t, s.Seek)
			s.Seek.VideoCueTimes = nil
			require.Equal(t, c.want, s.Seek)
		})
	}
}

// requireCueTimes checks the video cue times: sorted, without repeats, one per counted cue.
func requireCueTimes(t *testing.T, idx SeekIndex) {
	t.Helper()
	require.Len(t, idx.VideoCueTimes, idx.VideoCues)
	for i := 1; i < len(idx.VideoCueTimes); i++ {
		require.Less(t, idx.VideoCueTimes[i-1], idx.VideoCueTimes[i])
	}
}

func TestDescribeSource_CueTimes(t *testing.T) {
	s := DescribeSource(SourceHeader{
		Duration: 10 * time.Second,
		Tracks:   []HeaderTrack{{Number: 1, Type: HeaderTrackVideo, CodecID: "V_MPEG4/ISO/AVC"}},
		Cues: []HeaderCue{{Time: 4 * time.Second, Track: 1}, {Time: 0, Track: 1}, {Time: 4 * time.Second, Track: 0},
			{Time: 2 * time.Second, Track: 1}, {Time: 6 * time.Second, Track: 2}},
	})
	require.Equal(t, []time.Duration{0, 2 * time.Second, 4 * time.Second}, s.Seek.VideoCueTimes,
		"sorted, the repeat of 4 s dropped, the other track's cue left out")
	require.Equal(t, 3, s.Seek.VideoCues)
}

func TestDescribeSource_Edges(t *testing.T) {
	t.Run("no video, no size", func(t *testing.T) {
		s := DescribeSource(SourceHeader{
			Duration: time.Minute,
			Tracks:   []HeaderTrack{{Number: 1, Type: HeaderTrackAudio, CodecID: "A_OPUS", Channels: 2}},
			Cues:     cuesEvery(0, time.Second, time.Minute),
		})
		require.Nil(t, s.Video)
		require.Zero(t, s.BitrateKbps)
		require.Equal(t, SeekIndex{}, s.Seek, "cues without a video track index nothing the decision uses")
	})
	t.Run("the first video track is the video", func(t *testing.T) {
		s := DescribeSource(SourceHeader{Tracks: []HeaderTrack{
			{Number: 1, Type: HeaderTrackVideo, CodecID: "V_VP9", Width: 1280, Height: 720},
			{Number: 2, Type: HeaderTrackVideo, CodecID: "V_MPEG4/ISO/AVC"},
		}})
		require.Equal(t, &VideoStream{Track: 1, Codec: VideoVP9, Width: 1280, Height: 720}, s.Video,
			"VP9: no profile read, no frame rate in the header")
	})
	t.Run("unreadable CodecPrivate leaves the profile unknown", func(t *testing.T) {
		s := DescribeSource(SourceHeader{Tracks: []HeaderTrack{
			{Number: 1, Type: HeaderTrackVideo, CodecID: "V_MPEGH/ISO/HEVC", CodecPrivate: []byte{1, 2}},
		}})
		require.Equal(t, ProfileUnknown, s.Video.Profile)
		require.Zero(t, s.Video.BitDepth)
	})
	t.Run("no default audio: the first one", func(t *testing.T) {
		s := DescribeSource(SourceHeader{Tracks: []HeaderTrack{
			{Number: 4, Type: HeaderTrackAudio, CodecID: "A_AC3"},
			{Number: 5, Type: HeaderTrackAudio, CodecID: "A_EAC3"},
		}})
		a, ok := s.DefaultAudio()
		require.True(t, ok)
		require.Equal(t, int64(4), a.Track)
		_, ok = DescribeSource(SourceHeader{}).DefaultAudio()
		require.False(t, ok)
	})
}

func TestCodecsFromMatroska(t *testing.T) {
	video := map[string]VideoCodec{
		"V_MPEG4/ISO/AVC": VideoH264, "V_MPEGH/ISO/HEVC": VideoHEVC, "V_AV1": VideoAV1, "V_VP9": VideoVP9,
		"V_VP8": VideoVP8, "V_MPEG2": VideoMPEG2, "V_MPEG1": VideoMPEG2, "V_MS/VFW/FOURCC": VideoOther, "": VideoOther,
	}
	for id, want := range video {
		require.Equal(t, want, VideoCodecFromMatroska(id), id)
	}
	audio := map[string]AudioCodec{
		"A_AAC": AudioAAC, "A_AAC/MPEG4/LC": AudioAAC, "A_AC3": AudioAC3, "A_AC3/BSID9": AudioAC3, "A_EAC3": AudioEAC3,
		"A_DTS": AudioDTS, "A_DTS/EXPRESS": AudioDTS, "A_DTS/LOSSLESS": AudioDTS, "A_TRUEHD": AudioTrueHD, "A_MLP": AudioTrueHD,
		"A_FLAC": AudioFLAC, "A_OPUS": AudioOpus, "A_MPEG/L3": AudioMP3, "A_VORBIS": AudioVorbis,
		"A_PCM/INT/LIT": AudioPCM, "A_MPEG/L2": AudioOther, "": AudioOther,
	}
	for id, want := range audio {
		require.Equal(t, want, AudioCodecFromMatroska(id), id)
	}
	subs := map[string]SubtitleKind{
		"S_TEXT/UTF8": SubtitleText, "S_TEXT/ASCII": SubtitleText, "S_TEXT/WEBVTT": SubtitleText,
		"S_TEXT/ASS": SubtitleASS, "S_TEXT/SSA": SubtitleASS, "S_ASS": SubtitleASS, "S_SSA": SubtitleASS,
		"S_HDMV/PGS": SubtitleImage, "S_VOBSUB": SubtitleImage, "S_DVBSUB": SubtitleImage,
		"S_KATE": SubtitleOther, "": SubtitleOther,
	}
	for id, want := range subs {
		require.Equal(t, want, SubtitleKindFromMatroska(id), id)
	}
}
