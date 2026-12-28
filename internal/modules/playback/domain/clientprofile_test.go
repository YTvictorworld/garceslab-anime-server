package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResolveClientProfile_LGWebOSPresetIsTheServersTable(t *testing.T) {
	// Whatever else the TV sends, the server's table wins; only the model is kept.
	p, err := ResolveClientProfile(ClientProfile{
		Preset:     PresetLGWebOS,
		Model:      "OLED48C1",
		Containers: []Container{ContainerWebM},
		Audio:      []AudioSupport{{Codec: AudioDTS, MaxChannels: 8}},
	})
	require.NoError(t, err)
	require.Equal(t, LGWebOSProfile("OLED48C1"), p)

	// The table, as plan §3.3 says it.
	require.True(t, p.PlaysContainer(ContainerMatroska))
	require.True(t, p.PlaysContainer(ContainerMP4))
	require.True(t, p.PlaysHLS())
	require.Equal(t, HLSNative, p.HLS)
	require.True(t, p.PlaysVideo(VideoH264, ProfileH264High, 8))
	require.False(t, p.PlaysVideo(VideoH264, ProfileH264High10, 10), "Hi10p")
	require.False(t, p.PlaysVideo(VideoH264, ProfileH264High444, 8))
	require.True(t, p.PlaysVideo(VideoHEVC, ProfileHEVCMain, 8))
	require.True(t, p.PlaysVideo(VideoHEVC, ProfileHEVCMain10, 10))
	require.False(t, p.PlaysVideo(VideoHEVC, ProfileHEVCRExt, 12))
	require.False(t, p.PlaysVideo(VideoAV1, ProfileAV1Main, 8))
	for _, c := range []AudioCodec{AudioAAC, AudioAC3, AudioEAC3, AudioOpus, AudioMP3, AudioFLAC} {
		require.True(t, p.PlaysAudio(c, 2), c)
	}
	require.True(t, p.PlaysAudio(AudioAC3, 6))
	require.True(t, p.PlaysAudio(AudioEAC3, 6))
	require.False(t, p.PlaysAudio(AudioFLAC, 6), "FLAC 5.1")
	require.False(t, p.PlaysAudio(AudioDTS, 2))
	require.False(t, p.PlaysAudio(AudioTrueHD, 2))
	require.True(t, p.DrawsSubtitles(SubtitleText))
	require.True(t, p.DrawsSubtitles(SubtitleASS))
	require.False(t, p.DrawsSubtitles(SubtitleImage))
	require.Equal(t, 2160, p.MaxHeight)
	require.True(t, p.SelectsAudioTrack)
	require.True(t, p.CopiesHEVCInTS)
}

func TestResolveClientProfile_DeclaredBrowserKeepsOnlyKnownNames(t *testing.T) {
	p, err := ResolveClientProfile(ClientProfile{
		Preset:     PresetBrowser,
		Containers: []Container{ContainerMP4, "avi", ContainerMP4, ContainerHLSTS},
		Video: []VideoSupport{
			{Codec: VideoH264, Profiles: []VideoProfile{ProfileH264Main, "high-intra", ProfileH264High}},
			{Codec: VideoHEVC, MaxBitDepth: 10},
			{Codec: "h266", MaxBitDepth: 10},
			{Codec: VideoAV1, Profiles: []VideoProfile{"main-ultra"}}, // no known profile left
		},
		Audio:         []AudioSupport{{Codec: AudioAAC, MaxChannels: 6}, {Codec: "atmos"}, {Codec: AudioOpus, MaxChannels: -1}},
		Subtitles:     SubtitleSupport{Text: true, ASS: true, Image: true},
		MaxHeight:     -5,
		BandwidthKbps: 3800,
		HLS:           "flash",
	})
	require.NoError(t, err)
	require.Equal(t, ClientProfile{
		Preset:     PresetBrowser,
		Containers: []Container{ContainerMP4, ContainerHLSTS},
		Video: []VideoSupport{
			{Codec: VideoH264, Profiles: []VideoProfile{ProfileH264Main, ProfileH264High}},
			{Codec: VideoHEVC, MaxBitDepth: 10},
		},
		Audio:         []AudioSupport{{Codec: AudioAAC, MaxChannels: 6}, {Codec: AudioOpus}},
		Subtitles:     SubtitleSupport{Text: true, ASS: true, Image: true},
		BandwidthKbps: 3800,
	}, p)
	require.True(t, p.PlaysHLS(), "hls-ts in the containers is enough")

	p, err = ResolveClientProfile(ClientProfile{Preset: PresetBrowser, HLS: HLSMSE})
	require.NoError(t, err)
	require.Equal(t, HLSMSE, p.HLS)
	require.True(t, p.PlaysHLS())
	require.False(t, p.PlaysVideo(VideoH264, ProfileH264High, 8), "nothing declared: nothing plays")
}

func TestResolveClientProfile_UnknownPreset(t *testing.T) {
	for _, preset := range []string{"", "roku", "LG-WEBOS"} {
		_, err := ResolveClientProfile(ClientProfile{Preset: preset})
		require.ErrorIs(t, err, ErrUnknownPreset, preset)
	}
}

func TestClientProfile_Defaults(t *testing.T) {
	p := ClientProfile{
		Video: []VideoSupport{{Codec: VideoH264}, {Codec: VideoHEVC, Profiles: []VideoProfile{ProfileHEVCMain}, MaxBitDepth: 10}},
		Audio: []AudioSupport{{Codec: AudioAAC}, {Codec: AudioAAC, MaxChannels: 6}, {Codec: AudioFLAC}},
	}
	require.True(t, p.PlaysVideo(VideoH264, ProfileH264High444, 8), "no profiles listed: any profile")
	require.True(t, p.PlaysVideo(VideoH264, ProfileUnknown, 0), "unknown bit depth counts as 8")
	require.False(t, p.PlaysVideo(VideoH264, ProfileH264High10, 10), "no bit depth listed: 8-bit")
	require.False(t, p.PlaysVideo(VideoHEVC, ProfileUnknown, 8), "an unknown profile doesn't pass a profile list")
	require.False(t, p.PlaysVideo(VideoHEVC, ProfileHEVCMain10, 10), "profile not listed")

	ch, ok := p.AudioChannels(AudioAAC)
	require.True(t, ok)
	require.Equal(t, 6, ch, "the best entry wins")
	ch, ok = p.AudioChannels(AudioFLAC)
	require.True(t, ok)
	require.Equal(t, 2, ch, "no channels listed: stereo")
	require.True(t, p.PlaysAudio(AudioFLAC, 1))
	require.False(t, p.PlaysAudio(AudioFLAC, 6))
	_, ok = p.AudioChannels(AudioDTS)
	require.False(t, ok)

	require.False(t, p.PlaysHLS())
	require.False(t, p.DrawsSubtitles(SubtitleOther))
}
