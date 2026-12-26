package debridstream

import (
	"context"
	"testing"

	"seanime/internal/modules/playback/domain"
	releases "seanime/internal/modules/releases/contracts"

	"github.com/stretchr/testify/require"
)

// avcC without an SPS: the profile byte says it (High 8-bit, High 10).
func avcCRecord(profileIDC byte) []byte {
	return []byte{1, profileIDC, 0, 0x1e, 0xff, 0xe0, 1, 0, 6, 0x68, 0xeb, 0xe3, 0xcb, 0x22, 0xc0}
}

func probed(video string, private []byte, audio string, channels int) *releases.Tracks {
	return &releases.Tracks{
		Video: &releases.VideoTrack{CodecID: video, CodecPrivate: private, Width: 1920, Height: 1080},
		Audio: []releases.Track{{Number: 2, Languages: []string{"ja"}, CodecID: audio, Channels: channels}},
		Subtitles: []releases.Track{{Number: 3, Languages: []string{"es"}, CodecID: "S_TEXT/ASS",
			Kind: releases.KindText}},
		DurationMs: 1_420_000,
	}
}

func browserProfile() domain.ClientProfile {
	return domain.ClientProfile{
		Preset:     domain.PresetBrowser,
		Containers: []domain.Container{domain.ContainerMatroska, domain.ContainerMP4, domain.ContainerHLSTS},
		Video: []domain.VideoSupport{{Codec: domain.VideoH264, MaxBitDepth: 10,
			Profiles: []domain.VideoProfile{domain.ProfileH264Main, domain.ProfileH264High, domain.ProfileH264High10}}},
		Audio:     []domain.AudioSupport{{Codec: domain.AudioAAC, MaxChannels: 6}},
		Subtitles: domain.SubtitleSupport{Text: true, ASS: true, Image: true},
		HLS:       domain.HLSMSE,
	}
}

// How a probed file plays on the device: the start's own ladder with quality "original".
func TestPlaybackFitPerDevice(t *testing.T) {
	tv := playbackFit(domain.LGWebOSProfile(""))
	browser := playbackFit(browserProfile())
	h264 := probed("V_MPEG4/ISO/AVC", avcCRecord(100), "A_AAC", 2)
	hi10p := probed("V_MPEG4/ISO/AVC", avcCRecord(110), "A_AAC", 2)
	dts := probed("V_MPEG4/ISO/AVC", avcCRecord(100), "A_DTS", 6)
	hevc := probed("V_MPEGH/ISO/HEVC", []byte{1, 2}, "A_AAC", 2)

	require.Equal(t, releases.FitDirect, tv(h264))
	require.Equal(t, releases.FitConverted, tv(hi10p), "Hi10p on the TV needs the GPU")
	require.Equal(t, releases.FitRepackaged, tv(dts), "DTS: only the audio is converted")
	require.Equal(t, releases.FitDirect, browser(h264))
	require.Equal(t, releases.FitDirect, browser(hi10p), "this browser decodes High 10")
	require.Equal(t, releases.FitRepackaged, browser(dts))
	require.Equal(t, releases.FitConverted, browser(hevc), "a browser without HEVC")

	unknown := probed("V_MPEG4/ISO/AVC", avcCRecord(100), "A_AAC", 2)
	unknown.VideoUnknown, unknown.Video = true, nil
	require.Equal(t, releases.FitUnknown, tv(unknown), "a cache entry without the video track")
	require.Equal(t, releases.FitUnknown, tv(&releases.Tracks{NotMatroska: true}))
	require.Equal(t, releases.FitUnknown, tv(nil))
}

// The start's device reaches the ranking; a start without a profile (an old client, the TV) is
// ranked with the TV preset.
func TestDeviceProfileOfTheStart(t *testing.T) {
	require.Equal(t, domain.PresetLGWebOS, deviceProfileFrom(context.Background()).Preset)
	p := browserProfile()
	ctx := withDeviceProfile(context.Background(), &p)
	require.Equal(t, domain.PresetBrowser, deviceProfileFrom(ctx).Preset)
	require.True(t, deviceProfileFrom(ctx).DrawsSubtitles(domain.SubtitleImage))
	require.Equal(t, domain.PresetLGWebOS, deviceProfileFrom(withDeviceProfile(context.Background(), nil)).Preset)
	bad := domain.ClientProfile{Preset: "toaster"}
	require.Equal(t, domain.PresetLGWebOS, deviceProfileFrom(withDeviceProfile(context.Background(), &bad)).Preset)
}

// The probe options rank for the start's device: its fit, and whether it draws image subtitles.
func TestProbeOptionsRankForTheDevice(t *testing.T) {
	var o releases.TrackProbeOptions
	rankForDevice(context.Background(), &o)
	require.NotNil(t, o.Fit)
	require.False(t, o.DrawsImageSubtitles, "the TV preset: image subtitles need OCR")
	require.Equal(t, releases.FitConverted, o.Fit(probed("V_MPEG4/ISO/AVC", avcCRecord(110), "A_AAC", 2)))

	p := browserProfile()
	o = releases.TrackProbeOptions{}
	rankForDevice(withDeviceProfile(context.Background(), &p), &o)
	require.True(t, o.DrawsImageSubtitles)
	require.Equal(t, releases.FitDirect, o.Fit(probed("V_MPEG4/ISO/AVC", avcCRecord(110), "A_AAC", 2)))
}
