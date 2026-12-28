package domain

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Sources shaped like the generated test videos (scripts/fixtures/make-transcode-fixtures.sh):
// 1080p H.264 High 8-bit in MKV with a cue every 2 s unless the name says otherwise.

func video1080(codec VideoCodec, profile VideoProfile, depth int) *VideoStream {
	return &VideoStream{Track: 1, Codec: codec, Profile: profile, BitDepth: depth, Width: 1920, Height: 1080, FrameRate: 23.976}
}

func src(name string, v *VideoStream, audio ...AudioStream) Source {
	for i := range audio {
		audio[i].Track = int64(i + 2)
	}
	return Source{
		Container:   ContainerMatroska,
		Video:       v,
		Audio:       audio,
		Duration:    24 * time.Minute,
		BitrateKbps: 8800,
		Seek:        SeekIndex{VideoKeyframes: true, VideoCues: 720, LongestVideoGap: 2 * time.Second},
	}
}

func aud(codec AudioCodec, ch int, def bool) AudioStream {
	return AudioStream{Codec: codec, Channels: ch, Default: def, Language: "jpn"}
}

type fixtureSet struct {
	h264AAC, mp4, dual, dualAAC, dtsThenAAC, hi10pFLAC51, hevc10Opus, ac3, eac3, dts, trueHD, flac51,
	pgs, noCues, sparseCues, h264720, h264360, uhdHEVC, noAudio, hevc10DTS, hevc10AC3, av1, h264Unknown Source
}

func fixtures() fixtureSet {
	h264 := func() *VideoStream { return video1080(VideoH264, ProfileH264High, 8) }
	f := fixtureSet{
		h264AAC:     src("h264-aac", h264(), aud(AudioAAC, 2, true)),
		mp4:         src("h264-aac.mp4", h264(), aud(AudioAAC, 2, true)),
		dual:        src("h264-dual-audio", h264(), aud(AudioAAC, 2, true), aud(AudioAC3, 6, false)),
		dualAAC:     src("h264-two-aac", h264(), aud(AudioAAC, 2, true), aud(AudioAAC, 2, false)),
		dtsThenAAC:  src("h264-dts-then-aac", h264(), aud(AudioDTS, 6, true), aud(AudioAAC, 2, false)),
		hi10pFLAC51: src("hi10p-flac51", video1080(VideoH264, ProfileH264High10, 10), aud(AudioFLAC, 6, true)),
		hevc10Opus:  src("hevc10-opus", video1080(VideoHEVC, ProfileHEVCMain10, 10), aud(AudioOpus, 2, true)),
		ac3:         src("h264-ac3", h264(), aud(AudioAC3, 6, true)),
		eac3:        src("h264-eac3", h264(), aud(AudioEAC3, 6, true)),
		dts:         src("h264-dts", h264(), aud(AudioDTS, 6, true)),
		trueHD:      src("h264-truehd", h264(), aud(AudioTrueHD, 6, true)),
		flac51:      src("h264-flac51", h264(), aud(AudioFLAC, 6, true)),
		pgs:         src("h264-aac-pgs", h264(), aud(AudioAAC, 2, true)),
		noCues:      src("h264-aac-no-cues", h264(), aud(AudioAAC, 2, true)),
		sparseCues:  src("h264-aac-sparse-cues", h264(), aud(AudioAAC, 2, true)),
		h264720:     src("h264-720p", &VideoStream{Track: 1, Codec: VideoH264, Profile: ProfileH264High, BitDepth: 8, Width: 1280, Height: 720}, aud(AudioAAC, 2, true)),
		h264360:     src("h264-360p", &VideoStream{Track: 1, Codec: VideoH264, Profile: ProfileH264Main, BitDepth: 8, Width: 640, Height: 360}, aud(AudioAAC, 2, true)),
		uhdHEVC:     src("hevc10-2160p", &VideoStream{Track: 1, Codec: VideoHEVC, Profile: ProfileHEVCMain10, BitDepth: 10, Width: 3840, Height: 2160}, aud(AudioEAC3, 6, true)),
		noAudio:     src("h264-no-audio", h264()),
		hevc10DTS:   src("hevc10-dts", video1080(VideoHEVC, ProfileHEVCMain10, 10), aud(AudioDTS, 6, true)),
		hevc10AC3:   src("hevc10-ac3", video1080(VideoHEVC, ProfileHEVCMain10, 10), aud(AudioAC3, 6, true)),
		av1:         src("av1-aac", video1080(VideoAV1, ProfileAV1Main, 10), aud(AudioAAC, 2, true)),
		h264Unknown: src("h264-unknown-profile", video1080(VideoH264, ProfileUnknown, 0), aud(AudioAAC, 2, true)),
	}
	f.mp4.Container = ContainerMP4
	f.pgs.Subtitles = []SubtitleStream{
		{Track: 3, Kind: SubtitleImage, CodecID: "S_HDMV/PGS", Language: "eng"},
		{Track: 4, Kind: SubtitleText, CodecID: "S_TEXT/UTF8", Language: "eng"},
	}
	f.noCues.Seek = SeekIndex{}
	f.sparseCues.Seek = SeekIndex{VideoCues: 72, LongestVideoGap: 20 * time.Second}
	return f
}

func (f fixtureSet) all() map[string]Source {
	return map[string]Source{
		"h264-aac": f.h264AAC, "h264-aac.mp4": f.mp4, "dual": f.dual, "dual-aac": f.dualAAC, "dts-then-aac": f.dtsThenAAC,
		"hi10p-flac51": f.hi10pFLAC51, "hevc10-opus": f.hevc10Opus, "ac3": f.ac3, "eac3": f.eac3, "dts": f.dts,
		"truehd": f.trueHD, "flac51": f.flac51, "pgs": f.pgs, "no-cues": f.noCues, "sparse-cues": f.sparseCues,
		"720p": f.h264720, "360p": f.h264360, "2160p-hevc": f.uhdHEVC, "no-audio": f.noAudio,
		"hevc10-dts": f.hevc10DTS, "hevc10-ac3": f.hevc10AC3, "av1": f.av1, "h264-unknown": f.h264Unknown,
	}
}

// Test profiles modelled on what PR 1 measured (docs/features/browser-playback.md) and on plan
// §3.3: the TV preset, a Chromium (opens MKV, no HEVC, plays Hi10p and FLAC 5.1, one audio track),
// a Firefox that doesn't open MKV (the plan's remux case), a Safari (HLS natively, AC-3/E-AC-3,
// picks audio tracks) and a player without HLS.
type profileSet struct{ tv, chrome, firefox, safari, noHLS ClientProfile }

func profiles() profileSet {
	h264_8 := VideoSupport{Codec: VideoH264, Profiles: []VideoProfile{ProfileH264Baseline, ProfileH264Main, ProfileH264High}, MaxBitDepth: 8}
	hevc := VideoSupport{Codec: VideoHEVC, Profiles: []VideoProfile{ProfileHEVCMain, ProfileHEVCMain10}, MaxBitDepth: 10}
	allSubs := SubtitleSupport{Text: true, ASS: true, Image: true}
	return profileSet{
		tv: LGWebOSProfile(""),
		chrome: ClientProfile{
			Preset:     PresetBrowser,
			Containers: []Container{ContainerMatroska, ContainerWebM, ContainerMP4},
			Video: []VideoSupport{{Codec: VideoH264, MaxBitDepth: 10,
				Profiles: []VideoProfile{ProfileH264Baseline, ProfileH264Main, ProfileH264High, ProfileH264High10}}},
			Audio:     []AudioSupport{{Codec: AudioAAC, MaxChannels: 6}, {Codec: AudioOpus, MaxChannels: 2}, {Codec: AudioFLAC, MaxChannels: 6}, {Codec: AudioMP3}},
			Subtitles: allSubs, MaxHeight: 2160, HLS: HLSMSE,
		},
		firefox: ClientProfile{
			Preset:     PresetBrowser,
			Containers: []Container{ContainerWebM, ContainerMP4},
			Video:      []VideoSupport{h264_8, hevc},
			Audio:      []AudioSupport{{Codec: AudioAAC, MaxChannels: 6}, {Codec: AudioOpus, MaxChannels: 2}, {Codec: AudioFLAC, MaxChannels: 2}, {Codec: AudioMP3}},
			Subtitles:  allSubs, MaxHeight: 1080, HLS: HLSMSE,
		},
		safari: ClientProfile{
			Preset:     PresetBrowser,
			Containers: []Container{ContainerMP4, ContainerHLSTS},
			Video:      []VideoSupport{h264_8, hevc},
			Audio:      []AudioSupport{{Codec: AudioAAC, MaxChannels: 6}, {Codec: AudioAC3, MaxChannels: 6}, {Codec: AudioEAC3, MaxChannels: 8}},
			Subtitles:  allSubs, HLS: HLSNative, SelectsAudioTrack: true,
		},
		noHLS: ClientProfile{
			Preset:     PresetBrowser,
			Containers: []Container{ContainerMatroska, ContainerMP4},
			Video:      []VideoSupport{h264_8},
			Audio:      []AudioSupport{{Codec: AudioAAC, MaxChannels: 2}},
		},
	}
}

// summary is a decision in one line: path, quality, video, audio.
func summary(d Decision) string {
	var tiers []string
	for _, t := range d.Video.Tiers {
		tiers = append(tiers, fmt.Sprintf("%s:%dx%d@%d", t.Quality, t.Width, t.Height, t.VideoKbps))
	}
	video := fmt.Sprintf("%s:%s", d.Video.Action, d.Video.Codec)
	if len(tiers) > 0 {
		video += "[" + strings.Join(tiers, " ") + "]"
	}
	if d.Video.StartTier != "" {
		video += " start " + string(d.Video.StartTier)
	}
	audio := string(d.Audio.Action)
	if d.Audio.Action != ActionNone {
		audio = fmt.Sprintf("%s:%s:%dch#%d", d.Audio.Action, d.Audio.Codec, d.Audio.Channels, d.Audio.Track)
		if d.Audio.BitrateKbps > 0 {
			audio += fmt.Sprintf("@%d", d.Audio.BitrateKbps)
		}
	}
	return fmt.Sprintf("%s %s | video %s | audio %s", d.Path, d.Quality, video, audio)
}

const (
	rDirect      = "This device plays the file as it is"
	rMKV         = "This device can't open MKV files; the server repackages the video and audio without converting them"
	rTrack       = "This device plays only the first audio track of a file; the server repackages it so the chosen track plays"
	rCues        = "This file has no seek index the server can use to copy the video; the server converts it instead"
	rAuto        = "Auto quality chosen; the server converts the video"
	rPGS         = "This device can't draw image subtitles; they are shown as text once the server has recognised them"
	rAutoFast    = "Auto quality chosen; the connection is fast enough for the original, so the server repackages it without converting"
	rAutoUnknown = "Auto quality chosen; the connection's speed isn't known yet, so the original plays first and a lower quality follows if it stalls"
	rAutoStalled = "Auto quality chosen; the original stalled on this connection, so the server converts the video"
)

func withBandwidth(p ClientProfile, kbps int) ClientProfile {
	p.BandwidthKbps = kbps
	return p
}

func withBitrate(s Source, kbps int) Source {
	s.BitrateKbps = kbps
	return s
}

func TestDecidePath_Table(t *testing.T) {
	f := fixtures()
	p := profiles()
	cases := []struct {
		name    string
		src     Source
		p       ClientProfile
		req     Request
		want    string
		reasons []string
	}{
		// The TV: direct play stays the normal path; conversion only by exception.
		{"TV, H.264 + AAC", f.h264AAC, p.tv, Request{}, "direct original | video copy:h264 | audio copy:aac:2ch#2", []string{rDirect}},
		{"TV, HEVC 10-bit + Opus", f.hevc10Opus, p.tv, Request{}, "direct original | video copy:hevc | audio copy:opus:2ch#2", []string{rDirect}},
		{"TV, E-AC-3 5.1", f.eac3, p.tv, Request{}, "direct original | video copy:h264 | audio copy:eac3:6ch#2", []string{rDirect}},
		{"TV, 2160p HEVC", f.uhdHEVC, p.tv, Request{}, "direct original | video copy:hevc | audio copy:eac3:6ch#2", []string{rDirect}},
		{"TV, DTS", f.dts, p.tv, Request{}, "audio original | video copy:h264 | audio encode:aac:6ch#2@384",
			[]string{"The audio is DTS 5.1; the server converts it to AAC"}},
		{"TV, TrueHD", f.trueHD, p.tv, Request{}, "audio original | video copy:h264 | audio encode:aac:6ch#2@384",
			[]string{"The audio is TrueHD 5.1; the server converts it to AAC"}},
		{"TV, FLAC 5.1", f.flac51, p.tv, Request{}, "audio original | video copy:h264 | audio encode:aac:6ch#2@384",
			[]string{"The audio is FLAC 5.1; the server converts it to AAC"}},
		{"TV, Hi10p + FLAC 5.1", f.hi10pFLAC51, p.tv, Request{}, "full original | video encode:h264[original:1920x1080@6000] | audio encode:aac:6ch#2@384",
			[]string{"This device can't play H.264 10-bit video; the server converts it to H.264", "The audio is FLAC 5.1; the server converts it to AAC"}},
		{"TV, PGS chosen", f.pgs, p.tv, Request{SubtitleTrack: 3}, "direct original | video copy:h264 | audio copy:aac:2ch#2", []string{rDirect, rPGS}},
		{"TV, text subtitles chosen", f.pgs, p.tv, Request{SubtitleTrack: 4}, "direct original | video copy:h264 | audio copy:aac:2ch#2", []string{rDirect}},
		{"TV, no seek index, DTS", func() Source { s := f.dts; s.Seek = SeekIndex{}; return s }(), p.tv, Request{},
			"full original | video encode:h264[original:1920x1080@6000] | audio encode:aac:6ch#2@384",
			[]string{rCues, "The audio is DTS 5.1; the server converts it to AAC"}},
		{"TV, no seek index, but plays directly", f.noCues, p.tv, Request{}, "direct original | video copy:h264 | audio copy:aac:2ch#2", []string{rDirect}},
		{"TV, second audio track (AC-3)", f.dual, p.tv, Request{AudioTrack: 3}, "direct original | video copy:h264 | audio copy:ac3:6ch#3", []string{rDirect}},
		{"TV, HEVC 10-bit + DTS: the TV takes HEVC copied into MPEG-TS", f.hevc10DTS, p.tv, Request{},
			"audio original | video copy:hevc | audio encode:aac:6ch#2@384", []string{"The audio is DTS 5.1; the server converts it to AAC"}},
		{"TV, H.264 whose profile couldn't be read: plays directly", f.h264Unknown, p.tv, Request{},
			"direct original | video copy:h264 | audio copy:aac:2ch#2", []string{rDirect}},
		{"Chrome, H.264 whose profile couldn't be read: converted, and it says why", f.h264Unknown, p.chrome, Request{},
			"full original | video encode:h264[original:1920x1080@6000] | audio copy:aac:2ch#2",
			[]string{"The server couldn't read this video's format, so it converts it to H.264 to be sure it plays"}},
		{"TV, H.264 of unknown profile known to be 10-bit: converted", func() Source { s := f.h264Unknown; v := *s.Video; v.BitDepth = 10; s.Video = &v; return s }(), p.tv, Request{},
			"full original | video encode:h264[original:1920x1080@6000] | audio copy:aac:2ch#2",
			[]string{"The server couldn't read this video's format, so it converts it to H.264 to be sure it plays"}},
		{"TV, 720p chosen", f.h264AAC, p.tv, Request{Quality: Quality720p}, "full 720p | video encode:h264[720p:1280x720@3000] | audio copy:aac:2ch#2",
			[]string{"720p chosen; the server converts the video"}},
		{"TV, no audio", f.noAudio, p.tv, Request{}, "direct original | video copy:h264 | audio none", []string{rDirect}},
		{"TV, no audio, 480p", f.noAudio, p.tv, Request{Quality: Quality480p}, "full 480p | video encode:h264[480p:854x480@1200] | audio none",
			[]string{"480p chosen; the server converts the video"}},

		// Chromium.
		{"Chrome, H.264 + AAC", f.h264AAC, p.chrome, Request{}, "direct original | video copy:h264 | audio copy:aac:2ch#2", []string{rDirect}},
		{"Chrome, Hi10p + FLAC 5.1 plays", f.hi10pFLAC51, p.chrome, Request{}, "direct original | video copy:h264 | audio copy:flac:6ch#2", []string{rDirect}},
		{"Chrome, AC-3", f.ac3, p.chrome, Request{}, "audio original | video copy:h264 | audio encode:aac:6ch#2@384",
			[]string{"The audio is AC-3 5.1; the server converts it to AAC"}},
		{"Chrome, HEVC 10-bit + Opus", f.hevc10Opus, p.chrome, Request{}, "full original | video encode:h264[original:1920x1080@6000] | audio encode:aac:2ch#2@128",
			[]string{"This device can't play HEVC 10-bit video; the server converts it to H.264",
				"The audio is Opus, which the server can't repackage for this device; it converts it to AAC"}},
		{"Chrome, 2160p HEVC", f.uhdHEVC, p.chrome, Request{}, "full original | video encode:h264[original:3840x2160@16000] | audio encode:aac:6ch#2@384",
			[]string{"This device can't play HEVC 10-bit video; the server converts it to H.264", "The audio is E-AC-3 5.1; the server converts it to AAC"}},
		{"Chrome, DTS first (default)", f.dtsThenAAC, p.chrome, Request{}, "audio original | video copy:h264 | audio encode:aac:6ch#2@384",
			[]string{"The audio is DTS 5.1; the server converts it to AAC"}},
		{"Chrome, DTS first, AAC chosen: the track it plays by itself", f.dtsThenAAC, p.chrome, Request{AudioTrack: 3},
			"direct original | video copy:h264 | audio copy:aac:2ch#3", []string{rDirect}},
		{"Chrome, AC-3 second track chosen", f.dual, p.chrome, Request{AudioTrack: 3}, "audio original | video copy:h264 | audio encode:aac:6ch#3@384",
			[]string{"The audio is AC-3 5.1; the server converts it to AAC"}},
		{"Chrome, second AAC track chosen", f.dualAAC, p.chrome, Request{AudioTrack: 3}, "remux original | video copy:h264 | audio copy:aac:2ch#3", []string{rTrack}},
		{"Chrome, Auto at 3.8 Mbps", f.h264AAC, func() ClientProfile { c := p.chrome; c.BandwidthKbps = 3800; return c }(), Request{Quality: QualityAuto},
			"full auto | video encode:h264[1080p:1920x1080@6000 720p:1280x720@3000 480p:854x480@1200] start 720p | audio copy:aac:2ch#2", []string{rAuto}},
		// Auto plays the original, copied (no GPU), when the connection carries it with a 50%
		// margin (the 8.8 Mbps file needs 13.2 Mbps), or when its speed isn't known yet: a stall
		// then steps down to a converted tier.
		{"Chrome, Auto, bandwidth unknown: the original, copied", f.dts, p.chrome, Request{Quality: QualityAuto},
			"audio auto | video copy:h264 | audio encode:aac:6ch#2@384",
			[]string{rAutoUnknown, "The audio is DTS 5.1; the server converts it to AAC"}},
		{"Chrome, Auto at 20 Mbps: plays directly, but Auto copies it into a session", f.h264AAC, withBandwidth(p.chrome, 20000), Request{Quality: QualityAuto},
			"remux auto | video copy:h264 | audio copy:aac:2ch#2", []string{rAutoFast}},
		{"Chrome, Auto at exactly 1.5 times the bitrate", f.h264AAC, withBandwidth(p.chrome, 13200), Request{Quality: QualityAuto},
			"remux auto | video copy:h264 | audio copy:aac:2ch#2", []string{rAutoFast}},
		{"Chrome, Auto just under 1.5 times the bitrate: converted", f.h264AAC, withBandwidth(p.chrome, 13199), Request{Quality: QualityAuto},
			"full auto | video encode:h264[1080p:1920x1080@6000 720p:1280x720@3000 480p:854x480@1200] start 1080p | audio copy:aac:2ch#2", []string{rAuto}},
		{"Chrome, Auto, the file's bitrate unknown: the original, copied", withBitrate(f.h264AAC, 0), withBandwidth(p.chrome, 3800), Request{Quality: QualityAuto},
			"remux auto | video copy:h264 | audio copy:aac:2ch#2", []string{rAutoUnknown}},
		{"Chrome, Auto at 20 Mbps, HEVC can't be copied: converted", f.hevc10Opus, withBandwidth(p.chrome, 20000), Request{Quality: QualityAuto},
			"full auto | video encode:h264[1080p:1920x1080@6000 720p:1280x720@3000 480p:854x480@1200] start 1080p | audio encode:aac:2ch#2@128",
			[]string{rAuto, "The audio is Opus, which the server can't repackage for this device; it converts it to AAC"}},
		{"Chrome, Auto at 20 Mbps, no seek index: converted", f.noCues, withBandwidth(p.chrome, 20000), Request{Quality: QualityAuto},
			"full auto | video encode:h264[1080p:1920x1080@6000 720p:1280x720@3000 480p:854x480@1200] start 1080p | audio copy:aac:2ch#2", []string{rAuto}},
		{"Chrome, Auto, the original stalled, bandwidth unknown: converted below the original's bitrate", withBitrate(f.h264AAC, 5000), p.chrome,
			Request{Quality: QualityAuto, OriginalStalled: true},
			"full auto | video encode:h264[1080p:1920x1080@6000 720p:1280x720@3000 480p:854x480@1200] start 720p | audio copy:aac:2ch#2", []string{rAutoStalled}},
		{"Chrome, Auto, the original stalled although the last measurement said 20 Mbps", withBitrate(f.h264AAC, 5000), withBandwidth(p.chrome, 20000),
			Request{Quality: QualityAuto, OriginalStalled: true},
			"full auto | video encode:h264[1080p:1920x1080@6000 720p:1280x720@3000 480p:854x480@1200] start 720p | audio copy:aac:2ch#2", []string{rAutoStalled}},
		{"Chrome, Auto, the original stalled, the measurement is lower still", f.h264AAC, withBandwidth(p.chrome, 1500),
			Request{Quality: QualityAuto, OriginalStalled: true},
			"full auto | video encode:h264[1080p:1920x1080@6000 720p:1280x720@3000 480p:854x480@1200] start 480p | audio copy:aac:2ch#2", []string{rAutoStalled}},
		{"Chrome, 1080p on a 720p release", f.h264720, p.chrome, Request{Quality: Quality1080p}, "full 720p | video encode:h264[720p:1280x720@3000] | audio copy:aac:2ch#2",
			[]string{"720p chosen; the server converts the video", "This release is smaller than 1080p, so it plays at 720p"}},
		{"Chrome, Auto at 3.8 Mbps on a 720p release", f.h264720, withBandwidth(p.chrome, 3800), Request{Quality: QualityAuto},
			"full auto | video encode:h264[720p:1280x720@3000 480p:854x480@1200] start 720p | audio copy:aac:2ch#2", []string{rAuto}},
		{"Chrome, Auto on a 360p release", f.h264360, p.chrome, Request{Quality: QualityAuto}, "direct original | video copy:h264 | audio copy:aac:2ch#2",
			[]string{rDirect, "This release is smaller than 480p, so lower qualities aren't offered; it plays at the original quality"}},
		{"Chrome, PGS chosen: it draws them", f.pgs, p.chrome, Request{SubtitleTrack: 3}, "direct original | video copy:h264 | audio copy:aac:2ch#2", []string{rDirect}},

		// Firefox without MKV.
		{"Firefox, MKV: repackaged", f.h264AAC, p.firefox, Request{}, "remux original | video copy:h264 | audio copy:aac:2ch#2", []string{rMKV}},
		{"Firefox, MKV on Auto at 20 Mbps: repackaged, and it says why", f.h264AAC, withBandwidth(p.firefox, 20000), Request{Quality: QualityAuto},
			"remux auto | video copy:h264 | audio copy:aac:2ch#2", []string{rAutoFast, rMKV}},
		{"Firefox, MP4: direct", f.mp4, p.firefox, Request{}, "direct original | video copy:h264 | audio copy:aac:2ch#2", []string{rDirect}},
		{"Firefox, HEVC 10-bit + Opus in MKV: HEVC isn't copied into MPEG-TS for a browser", f.hevc10Opus, p.firefox, Request{},
			"full original | video encode:h264[original:1920x1080@6000] | audio encode:aac:2ch#2@128",
			[]string{"This device can't play HEVC 10-bit video repackaged by the server; the server converts it to H.264",
				"The audio is Opus, which the server can't repackage for this device; it converts it to AAC"}},
		{"Firefox, AV1 in MKV: AV1 is never copied into MPEG-TS", f.av1, func() ClientProfile {
			ff := p.firefox
			ff.Video = append(ff.Video, VideoSupport{Codec: VideoAV1, MaxBitDepth: 10})
			return ff
		}(), Request{}, "full original | video encode:h264[original:1920x1080@6000] | audio copy:aac:2ch#2",
			[]string{"This device can't play AV1 10-bit video repackaged by the server; the server converts it to H.264"}},
		{"Firefox, FLAC 5.1", f.flac51, p.firefox, Request{}, "audio original | video copy:h264 | audio encode:aac:6ch#2@384",
			[]string{"The audio is FLAC 5.1; the server converts it to AAC"}},
		{"Firefox, sparse cues: can't copy", f.sparseCues, p.firefox, Request{}, "full original | video encode:h264[original:1920x1080@6000] | audio copy:aac:2ch#2", []string{rCues}},
		{"Firefox, no cues: can't copy", f.noCues, p.firefox, Request{}, "full original | video encode:h264[original:1920x1080@6000] | audio copy:aac:2ch#2", []string{rCues}},
		{"Firefox, 2160p shrunk to what it shows", f.uhdHEVC, p.firefox, Request{}, "full original | video encode:h264[original:1920x1080@6000] | audio encode:aac:6ch#2@384",
			[]string{"The video is 2160p, more than this device shows; the server converts it to 1080p", "The audio is E-AC-3 5.1; the server converts it to AAC"}},

		// Safari.
		{"Safari, AC-3 in MKV: repackaged", f.ac3, p.safari, Request{}, "remux original | video copy:h264 | audio copy:ac3:6ch#2", []string{rMKV}},
		{"Safari, HEVC 10-bit + AC-3 in MKV: HLS needs fMP4 for HEVC, so it is converted", f.hevc10AC3, p.safari, Request{},
			"full original | video encode:h264[original:1920x1080@6000] | audio copy:ac3:6ch#2",
			[]string{"This device can't play HEVC 10-bit video repackaged by the server; the server converts it to H.264"}},
		{"Safari, 480p", f.h264AAC, p.safari, Request{Quality: Quality480p}, "full 480p | video encode:h264[480p:854x480@1200] | audio copy:aac:2ch#2",
			[]string{"480p chosen; the server converts the video"}},

		// No HLS at all: only direct play.
		{"no HLS, H.264 + AAC", f.h264AAC, p.noHLS, Request{}, "direct original | video copy:h264 | audio copy:aac:2ch#2", []string{rDirect}},
		{"no HLS, 720p asked", f.h264AAC, p.noHLS, Request{Quality: Quality720p}, "direct original | video copy:h264 | audio copy:aac:2ch#2",
			[]string{rDirect, "This device can't play the server's converted video, so it plays at the original quality"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, err := DecidePath(c.src, c.p, c.req)
			require.NoError(t, err)
			require.Equal(t, c.want, summary(d))
			require.Equal(t, c.reasons, d.Reasons)
			require.Equal(t, c.src.BitrateKbps, d.SourceBitrateKbps)
		})
	}
}

func TestDecidePath_QualityMenu(t *testing.T) {
	f := fixtures()
	p := profiles()
	all := []Quality{QualityOriginal, Quality1080p, Quality720p, Quality480p, QualityAuto}
	cases := []struct {
		name string
		src  Source
		p    ClientProfile
		want []Quality
	}{
		{"1080p on the TV", f.h264AAC, p.tv, all},
		{"1080p in Chrome", f.h264AAC, p.chrome, all},
		{"720p release", f.h264720, p.chrome, []Quality{QualityOriginal, Quality720p, Quality480p, QualityAuto}},
		{"360p release", f.h264360, p.chrome, []Quality{QualityOriginal}},
		{"no HLS", f.h264AAC, p.noHLS, []Quality{QualityOriginal}},
	}
	for _, c := range cases {
		d, err := DecidePath(c.src, c.p, Request{})
		require.NoError(t, err, c.name)
		require.Equal(t, c.want, d.Qualities, c.name)
		require.Equal(t, c.want, OfferedQualities(c.src, c.p), c.name)
	}
}

func TestDecidePath_Errors(t *testing.T) {
	f := fixtures()
	p := profiles()
	cases := []struct {
		name string
		src  Source
		p    ClientProfile
		req  Request
		want error
	}{
		{"no video", Source{Container: ContainerMatroska, Audio: []AudioStream{{Track: 1, Codec: AudioAAC}}}, p.tv, Request{}, ErrNoVideo},
		{"unknown quality", f.h264AAC, p.tv, Request{Quality: "4k"}, ErrUnknownQuality},
		{"unknown audio track", f.h264AAC, p.tv, Request{AudioTrack: 9}, ErrUnknownAudioTrack},
		{"the video track is not an audio track", f.h264AAC, p.tv, Request{AudioTrack: 1}, ErrUnknownAudioTrack},
		{"a subtitle track is not an audio track", f.pgs, p.tv, Request{AudioTrack: 3}, ErrUnknownAudioTrack},
		{"unknown subtitle track", f.pgs, p.tv, Request{SubtitleTrack: 9}, ErrUnknownSubtitleTrack},
		{"no HLS and DTS", f.dts, p.noHLS, Request{}, ErrNoPlayablePath},
		{"no HLS and HEVC", f.hevc10Opus, p.noHLS, Request{}, ErrNoPlayablePath},
		{"nothing declared", f.h264AAC, ClientProfile{Preset: PresetBrowser}, Request{}, ErrNoPlayablePath},
	}
	for _, c := range cases {
		_, err := DecidePath(c.src, c.p, c.req)
		require.ErrorIs(t, err, c.want, c.name)
	}
}

// Every fixture × profile × quality × audio track × subtitle track: the decision keeps the
// ladder's rules, and it is the cheapest one (no earlier rung applies to the checked request).
func TestDecidePath_Exhaustive(t *testing.T) {
	ps := profiles()
	profileList := map[string]ClientProfile{"tv": ps.tv, "chrome": ps.chrome, "firefox": ps.firefox, "safari": ps.safari, "no-hls": ps.noHLS,
		"chrome-20mbps": withBandwidth(ps.chrome, 20000), "firefox-1.5mbps": withBandwidth(ps.firefox, 1500)}
	qualities := []Quality{"", QualityOriginal, Quality1080p, Quality720p, Quality480p, QualityAuto}
	rungs := []struct {
		path Path
		rung Rung
	}{{PathDirect, DirectRung}, {PathRemux, RemuxRung}, {PathAudio, AudioRung}, {"auto-copy", AutoCopyRung}, {PathFull, FullRung}}

	n := 0
	for srcName, s := range fixtures().all() {
		audioTracks := []int64{0}
		for _, a := range s.Audio {
			audioTracks = append(audioTracks, a.Track)
		}
		subTracks := []int64{0}
		for _, st := range s.Subtitles {
			subTracks = append(subTracks, st.Track)
		}
		for pName, p := range profileList {
			for _, q := range qualities {
				for _, at := range audioTracks {
					for _, sub := range subTracks {
						for _, stalled := range []bool{false, true} {
							req := Request{AudioTrack: at, SubtitleTrack: sub, Quality: q, OriginalStalled: stalled}
							name := fmt.Sprintf("%s/%s/%q/audio %d/sub %d/stalled %v", srcName, pName, q, at, sub, stalled)
							n++
							d, err := DecidePath(s, p, req)
							if err != nil {
								require.ErrorIs(t, err, ErrNoPlayablePath, name)
								require.False(t, p.PlaysHLS(), "%s: only a device without HLS can be left without a path", name)
								continue
							}
							require.NotEmpty(t, d.Reasons, name)
							require.Equal(t, OfferedQualities(s, p), d.Qualities, name)
							require.Contains(t, d.Qualities, d.Quality, "%s: the quality that plays is in the menu", name)
							require.Equal(t, d.Path.NeedsConversion(), d.Video.Action == ActionEncode, name)

							// The chosen (or default) audio track is the one planned.
							wantTrack := at
							if wantTrack == 0 {
								if a, ok := s.DefaultAudio(); ok {
									wantTrack = a.Track
								}
							}
							if wantTrack == 0 {
								require.Equal(t, ActionNone, d.Audio.Action, name)
							} else {
								require.Equal(t, wantTrack, d.Audio.Track, name)
							}

							switch d.Path {
							case PathDirect:
								require.Equal(t, QualityOriginal, d.Quality, name)
								require.True(t, p.PlaysContainer(s.Container), name)
								require.True(t, videoPlayable(s.Video, p), name)
								require.NotEqual(t, ActionEncode, d.Audio.Action, name)
							case PathRemux, PathAudio:
								if d.Quality == QualityAuto {
									// Auto playing the original, copied: never once it stalled.
									require.Equal(t, QualityAuto, req.Quality, name)
									require.False(t, req.OriginalStalled, name)
								} else {
									require.Equal(t, QualityOriginal, d.Quality, name)
								}
								require.True(t, s.Seek.VideoKeyframes, "%s: copying the video needs the Cues", name)
								require.True(t, p.PlaysHLS(), name)
								require.Equal(t, ActionCopy, d.Video.Action, name)
								require.True(t, tsCopyable(s.Video, p), "%s: %s copied into MPEG-TS", name, s.Video.Codec)
								if d.Path == PathRemux {
									require.NotEqual(t, ActionEncode, d.Audio.Action, name)
								} else {
									require.Equal(t, ActionEncode, d.Audio.Action, name)
								}
							case PathFull:
								require.Equal(t, VideoH264, d.Video.Codec, name)
								require.NotEmpty(t, d.Video.Tiers, name)
								require.LessOrEqual(t, len(d.Video.Tiers), MaxTiers, name)
								for _, tier := range d.Video.Tiers {
									if p.MaxHeight > 0 {
										require.LessOrEqual(t, tier.Height, p.MaxHeight, name)
									}
									if tier.Quality == QualityOriginal {
										require.LessOrEqual(t, tier.Height, s.Video.Height, name)
									}
								}
								require.Equal(t, d.Quality == QualityAuto, d.Video.StartTier != "", name)
							default:
								t.Fatalf("%s: unexpected path %s", name, d.Path)
							}
							if d.Audio.Action == ActionEncode {
								require.Equal(t, AudioAAC, d.Audio.Codec, name)
								require.Contains(t, []int{2, 6}, d.Audio.Channels, name)
							}

							// The cheapest: no earlier rung applies to the checked request.
							checked, _, err := checkRequest(s, p, req)
							require.NoError(t, err)
							for _, r := range rungs {
								if r.path == d.Path {
									break
								}
								_, ok := r.rung(s, p, checked)
								require.False(t, ok, "%s: %s applies before %s", name, r.path, d.Path)
							}
						}
					}
				}
			}
		}
	}
	require.Greater(t, n, 1000)
}

// A rung can be plugged into the ladder: here one that sends AV1 to a pretend "av1-passthrough"
// path before the full conversion. The ladder still checks the request and adds the menu, the
// bitrate and the notes to the plugged rung's decision.
func TestLadder_PluggedRung(t *testing.T) {
	const pathPassthrough Path = "av1-passthrough"
	passthrough := func(s Source, p ClientProfile, req Request) (Decision, bool) {
		if s.Video.Codec != VideoAV1 || req.Quality != QualityOriginal {
			return Decision{}, false
		}
		return Decision{Path: pathPassthrough, Quality: QualityOriginal, Video: VideoPlan{Action: ActionCopy, Codec: VideoAV1},
			Audio: AudioPlan{Action: ActionCopy, Track: req.AudioTrack}, Reasons: []string{"AV1 passes through"}}, true
	}
	l := DefaultLadder()
	l = slices.Insert(l, len(l)-1, Rung(passthrough))
	require.Len(t, l, 6)

	av1 := src("av1", &VideoStream{Track: 1, Codec: VideoAV1, Profile: ProfileAV1Main, BitDepth: 10, Width: 1920, Height: 1080}, aud(AudioAAC, 2, true))
	av1.Subtitles = []SubtitleStream{{Track: 3, Kind: SubtitleImage}}
	tv := LGWebOSProfile("")

	d, err := l.Decide(av1, tv, Request{SubtitleTrack: 3})
	require.NoError(t, err)
	require.Equal(t, pathPassthrough, d.Path)
	require.Equal(t, int64(2), d.Audio.Track, "the request reached the rung checked (default audio resolved)")
	require.Equal(t, []string{"AV1 passes through", rPGS}, d.Reasons)
	require.Equal(t, OfferedQualities(av1, tv), d.Qualities)
	require.Equal(t, 8800, d.SourceBitrateKbps)

	// Not its case: the rungs around it still decide.
	d, err = l.Decide(av1, tv, Request{Quality: Quality720p})
	require.NoError(t, err)
	require.Equal(t, PathFull, d.Path)
	d, err = l.Decide(fixtures().h264AAC, tv, Request{})
	require.NoError(t, err)
	require.Equal(t, PathDirect, d.Path)

	// The default ladder converts the same file.
	d, err = DecidePath(av1, tv, Request{})
	require.NoError(t, err)
	require.Equal(t, PathFull, d.Path)
	require.Equal(t, []string{"This device can't play AV1 10-bit video; the server converts it to H.264"}, d.Reasons)

	// Without the full rung, a file the TV can't play has no path; an empty ladder has none.
	_, err = Ladder{DirectRung, RemuxRung, AudioRung}.Decide(fixtures().hi10pFLAC51, tv, Request{})
	require.ErrorIs(t, err, ErrNoPlayablePath)
	_, err = Ladder{}.Decide(fixtures().h264AAC, tv, Request{})
	require.ErrorIs(t, err, ErrNoPlayablePath)

	// The order is the ladder's: full first would convert what plays directly.
	d, err = Ladder{FullRung, DirectRung}.Decide(fixtures().h264AAC, tv, Request{})
	require.NoError(t, err)
	require.Equal(t, PathFull, d.Path)
	require.Equal(t, []string{"The server converts the video"}, d.Reasons)
}

func TestPath_NeedsConversion(t *testing.T) {
	for _, p := range []Path{PathDirect, PathRemux, PathAudio} {
		require.False(t, p.NeedsConversion(), p)
	}
	require.True(t, PathFull.NeedsConversion())
}

func TestReasonLabels(t *testing.T) {
	require.Equal(t, "MP3 mono", audioLabel(AudioStream{Codec: AudioMP3, Channels: 1}))
	require.Equal(t, "AAC", audioLabel(AudioStream{Codec: AudioAAC, Channels: 2}))
	require.Equal(t, "DTS 7.1", audioLabel(AudioStream{Codec: AudioDTS, Channels: 8}))
	require.Equal(t, "PCM with 4 channels", audioLabel(AudioStream{Codec: AudioPCM, Channels: 4}))
	require.Equal(t, "an unknown format", AudioOther.displayName())
	require.Equal(t, "H.264 4:4:4", videoLabel(&VideoStream{Codec: VideoH264, Profile: ProfileH264High444, BitDepth: 8}))
	require.Equal(t, "H.264 4:2:2", videoLabel(&VideoStream{Codec: VideoH264, Profile: ProfileH264High422}))
	require.Equal(t, "VP9", videoLabel(&VideoStream{Codec: VideoVP9}))
	require.Equal(t, "This device can't open WebM files; the server repackages the video and audio without converting them",
		reasonRemuxContainer(ContainerWebM))
}

// #376 review: a track the request named is marked chosen (the master playlist lets players
// select only it); the file's default, taken when none was named, isn't.
func TestTheNamedAudioTrackIsChosen(t *testing.T) {
	f := fixtures()
	p := profiles()
	d, err := DecidePath(f.dual, p.tv, Request{AudioTrack: 3})
	require.NoError(t, err)
	require.EqualValues(t, 3, d.Audio.Track)
	require.True(t, d.Audio.Chosen)
	d, err = DecidePath(f.dual, p.tv, Request{})
	require.NoError(t, err)
	require.False(t, d.Audio.Chosen, "the file's default, nobody picked it")
}
