package domain

import (
	"errors"
	"fmt"
	"slices"
)

// Client capability profiles (plan #100, §3.3): what a device plays as it is. The TV sends only
// the name of a preset kept here on the server, so a wrong guess about the TV is fixed with a
// server update; a browser declares what it detected (MediaCapabilities, canPlayType).

// Presets a client can name.
const (
	PresetLGWebOS = "lg-webos"
	PresetBrowser = "browser"
)

// HLSSupport is how a client plays HLS.
type HLSSupport string

const (
	HLSNone   HLSSupport = ""
	HLSNative HLSSupport = "native" // the media element plays the playlist (webOS, Safari)
	HLSMSE    HLSSupport = "mse"    // hls.js over Media Source Extensions
)

// ClientProfile is what a device plays. A missing entry means "not supported": a codec not
// listed doesn't play, 0 channels means stereo, a bit depth of 0 means 8-bit.
type ClientProfile struct {
	Preset string
	// Model is the TV's model as it reports it; kept for the logs and for fixing a model's
	// preset on the server.
	Model      string
	Containers []Container
	Video      []VideoSupport
	Audio      []AudioSupport
	Subtitles  SubtitleSupport
	// MaxHeight is the tallest video the device shows; 0 when it didn't say (no limit).
	MaxHeight int
	// BandwidthKbps is the client's last measured speed of the connection to this server; 0
	// when unknown. "Auto" starts on the tier it allows.
	BandwidthKbps int
	HLS           HLSSupport
	// SelectsAudioTrack is true when the device can play any audio track of a file it opens
	// itself. Chrome and Firefox play only the first track they can decode, so another chosen
	// track needs the server's repackaging.
	SelectsAudioTrack bool
	// CopiesHEVCInTS is true when the device plays HEVC video the server copies into its
	// MPEG-TS HLS segments. Only the TV's preset says so: Apple's HLS needs fMP4 segments for
	// HEVC, and the server makes MPEG-TS, so a browser gets HEVC converted when the file itself
	// can't be played.
	CopiesHEVCInTS bool
}

// VideoSupport is one video codec a device plays.
type VideoSupport struct {
	Codec VideoCodec
	// Profiles lists the profiles it plays; empty means any profile within MaxBitDepth.
	Profiles []VideoProfile
	// MaxBitDepth is the highest bit depth it decodes; 0 means 8.
	MaxBitDepth int
}

// AudioSupport is one audio codec a device plays.
type AudioSupport struct {
	Codec AudioCodec
	// MaxChannels is the most channels it plays; 0 means 2.
	MaxChannels int
}

// SubtitleSupport says which subtitle kinds the device draws itself.
type SubtitleSupport struct {
	Text  bool
	ASS   bool
	Image bool
}

var (
	// ErrUnknownPreset is returned for a profile that names no preset the server knows.
	ErrUnknownPreset = errors.New("unknown client profile preset")
)

// LGWebOSProfile is the server's table for LG webOS TVs (plan §3.3): MKV and MP4; H.264 up to
// High 8-bit; HEVC Main and Main 10; AAC, AC-3, E-AC-3, Opus, MP3 and FLAC, with FLAC only in
// stereo; no DTS, no TrueHD; text and ASS subtitles (ASS shown as text), no image subtitles;
// up to 2160p; HLS played natively.
func LGWebOSProfile(model string) ClientProfile {
	return ClientProfile{
		Preset:     PresetLGWebOS,
		Model:      model,
		Containers: []Container{ContainerMatroska, ContainerMP4, ContainerHLSTS},
		Video: []VideoSupport{
			{Codec: VideoH264, Profiles: []VideoProfile{ProfileH264Baseline, ProfileH264Main, ProfileH264High}, MaxBitDepth: 8},
			{Codec: VideoHEVC, Profiles: []VideoProfile{ProfileHEVCMain, ProfileHEVCMain10}, MaxBitDepth: 10},
		},
		Audio: []AudioSupport{
			{Codec: AudioAAC, MaxChannels: 6},
			{Codec: AudioAC3, MaxChannels: 6},
			{Codec: AudioEAC3, MaxChannels: 8},
			{Codec: AudioOpus, MaxChannels: 2},
			{Codec: AudioMP3, MaxChannels: 2},
			{Codec: AudioFLAC, MaxChannels: 2},
		},
		Subtitles:         SubtitleSupport{Text: true, ASS: true},
		MaxHeight:         2160,
		HLS:               HLSNative,
		SelectsAudioTrack: true,
		CopiesHEVCInTS:    true,
	}
}

// ResolveClientProfile turns what a client sent into the profile the decision uses: a server
// preset replaces whatever else was sent (only the model is kept); a declared browser profile
// keeps only the names the server knows, so an unknown codec is "not supported".
func ResolveClientProfile(sent ClientProfile) (ClientProfile, error) {
	switch sent.Preset {
	case PresetLGWebOS:
		return LGWebOSProfile(sent.Model), nil
	case PresetBrowser:
		return normalizeDeclared(sent), nil
	}
	return ClientProfile{}, fmt.Errorf("%w: %q", ErrUnknownPreset, sent.Preset)
}

func normalizeDeclared(p ClientProfile) ClientProfile {
	out := ClientProfile{
		Preset:            p.Preset,
		Model:             p.Model,
		Subtitles:         p.Subtitles,
		MaxHeight:         max(p.MaxHeight, 0),
		BandwidthKbps:     max(p.BandwidthKbps, 0),
		SelectsAudioTrack: p.SelectsAudioTrack,
		CopiesHEVCInTS:    p.CopiesHEVCInTS,
	}
	switch p.HLS {
	case HLSNative, HLSMSE:
		out.HLS = p.HLS
	}
	for _, c := range p.Containers {
		if knownContainer(c) && !slices.Contains(out.Containers, c) {
			out.Containers = append(out.Containers, c)
		}
	}
	for _, v := range p.Video {
		if !knownVideoCodec(v.Codec) {
			continue
		}
		s := VideoSupport{Codec: v.Codec, MaxBitDepth: max(v.MaxBitDepth, 0)}
		for _, pr := range v.Profiles {
			if knownProfile(v.Codec, pr) {
				s.Profiles = append(s.Profiles, pr)
			}
		}
		if len(v.Profiles) > 0 && len(s.Profiles) == 0 {
			continue // it listed profiles, none the server knows: nothing it surely plays
		}
		out.Video = append(out.Video, s)
	}
	for _, a := range p.Audio {
		if knownAudioCodec(a.Codec) {
			out.Audio = append(out.Audio, AudioSupport{Codec: a.Codec, MaxChannels: max(a.MaxChannels, 0)})
		}
	}
	return out
}

// PlaysContainer reports whether the device opens files of this container itself.
func (p ClientProfile) PlaysContainer(c Container) bool {
	return slices.Contains(p.Containers, c)
}

// PlaysHLS reports whether the device plays the server's HLS streams (MPEG-TS segments).
func (p ClientProfile) PlaysHLS() bool {
	return p.HLS != HLSNone || p.PlaysContainer(ContainerHLSTS)
}

// PlaysVideo reports whether the device decodes this video codec, profile and bit depth. An
// unknown profile only passes a codec entry that lists no profiles.
func (p ClientProfile) PlaysVideo(codec VideoCodec, profile VideoProfile, bitDepth int) bool {
	if bitDepth == 0 {
		bitDepth = 8
	}
	for _, v := range p.Video {
		if v.Codec != codec {
			continue
		}
		maxDepth := v.MaxBitDepth
		if maxDepth == 0 {
			maxDepth = 8
		}
		if bitDepth > maxDepth {
			continue
		}
		if len(v.Profiles) == 0 || slices.Contains(v.Profiles, profile) {
			return true
		}
	}
	return false
}

// AudioChannels returns the most channels the device plays in this codec, and whether it plays
// the codec at all.
func (p ClientProfile) AudioChannels(codec AudioCodec) (int, bool) {
	best, found := 0, false
	for _, a := range p.Audio {
		if a.Codec != codec {
			continue
		}
		ch := a.MaxChannels
		if ch == 0 {
			ch = 2
		}
		best, found = max(best, ch), true
	}
	return best, found
}

// PlaysAudio reports whether the device plays this codec with this many channels.
func (p ClientProfile) PlaysAudio(codec AudioCodec, channels int) bool {
	maxCh, ok := p.AudioChannels(codec)
	return ok && channels <= maxCh
}

// DrawsSubtitles reports whether the device draws this kind of subtitles itself.
func (p ClientProfile) DrawsSubtitles(kind SubtitleKind) bool {
	switch kind {
	case SubtitleText:
		return p.Subtitles.Text
	case SubtitleASS:
		return p.Subtitles.ASS
	case SubtitleImage:
		return p.Subtitles.Image
	}
	return false
}

func knownContainer(c Container) bool {
	switch c {
	case ContainerMatroska, ContainerWebM, ContainerMP4, ContainerHLSTS:
		return true
	}
	return false
}

func knownVideoCodec(c VideoCodec) bool {
	switch c {
	case VideoH264, VideoHEVC, VideoAV1, VideoVP9, VideoVP8, VideoMPEG2:
		return true
	}
	return false
}

func knownAudioCodec(c AudioCodec) bool {
	switch c {
	case AudioAAC, AudioAC3, AudioEAC3, AudioDTS, AudioTrueHD, AudioFLAC, AudioOpus, AudioMP3, AudioVorbis, AudioPCM:
		return true
	}
	return false
}

func knownProfile(c VideoCodec, p VideoProfile) bool {
	switch c {
	case VideoH264:
		switch p {
		case ProfileH264Baseline, ProfileH264Main, ProfileH264Extended, ProfileH264High,
			ProfileH264High10, ProfileH264High422, ProfileH264High444:
			return true
		}
	case VideoHEVC:
		switch p {
		case ProfileHEVCMain, ProfileHEVCMain10, ProfileHEVCMainStill, ProfileHEVCRExt, ProfileHEVCSCC:
			return true
		}
	case VideoAV1:
		switch p {
		case ProfileAV1Main, ProfileAV1High, ProfileAV1Professional:
			return true
		}
	}
	return false
}
