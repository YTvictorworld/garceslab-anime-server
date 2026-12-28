package domain

import "strings"

// The names the playback decision uses for containers, codecs and subtitle kinds (plan #100,
// §3.2–3.3). They are the same short lower-case names the clients declare in their capability
// profile, so a profile and a source compare by plain equality.

// Container is a file or stream format.
type Container string

const (
	ContainerMatroska Container = "mkv"
	ContainerWebM     Container = "webm"
	ContainerMP4      Container = "mp4"
	// ContainerHLSTS is HLS with MPEG-TS segments: what the server's repackaging and conversion
	// produce.
	ContainerHLSTS Container = "hls-ts"
)

// VideoCodec is a video compression format.
type VideoCodec string

const (
	VideoH264  VideoCodec = "h264"
	VideoHEVC  VideoCodec = "hevc"
	VideoAV1   VideoCodec = "av1"
	VideoVP9   VideoCodec = "vp9"
	VideoVP8   VideoCodec = "vp8"
	VideoMPEG2 VideoCodec = "mpeg2"
	// VideoOther is any codec the server doesn't know; no client plays it as it is.
	VideoOther VideoCodec = "other"
)

// AudioCodec is an audio compression format.
type AudioCodec string

const (
	AudioAAC    AudioCodec = "aac"
	AudioAC3    AudioCodec = "ac3"
	AudioEAC3   AudioCodec = "eac3"
	AudioDTS    AudioCodec = "dts"
	AudioTrueHD AudioCodec = "truehd"
	AudioFLAC   AudioCodec = "flac"
	AudioOpus   AudioCodec = "opus"
	AudioMP3    AudioCodec = "mp3"
	AudioVorbis AudioCodec = "vorbis"
	AudioPCM    AudioCodec = "pcm"
	AudioOther  AudioCodec = "other"
)

// SubtitleKind is how a subtitle track is drawn.
type SubtitleKind string

const (
	// SubtitleText is plain timed text (SRT, WebVTT).
	SubtitleText SubtitleKind = "text"
	// SubtitleASS is styled text (ASS/SSA) that needs its fonts.
	SubtitleASS SubtitleKind = "ass"
	// SubtitleImage is pictures of text (PGS, VobSub, DVB): only a client that draws images
	// shows them, the others get them as recognised text (plan §5).
	SubtitleImage SubtitleKind = "image"
	SubtitleOther SubtitleKind = "other"
)

// VideoCodecFromMatroska maps a Matroska CodecID (V_…) to the video codec.
func VideoCodecFromMatroska(codecID string) VideoCodec {
	switch {
	case codecID == "V_MPEG4/ISO/AVC":
		return VideoH264
	case codecID == "V_MPEGH/ISO/HEVC":
		return VideoHEVC
	case codecID == "V_AV1":
		return VideoAV1
	case codecID == "V_VP9":
		return VideoVP9
	case codecID == "V_VP8":
		return VideoVP8
	case codecID == "V_MPEG2" || codecID == "V_MPEG1":
		return VideoMPEG2
	}
	return VideoOther
}

// AudioCodecFromMatroska maps a Matroska CodecID (A_…) to the audio codec.
func AudioCodecFromMatroska(codecID string) AudioCodec {
	switch {
	case strings.HasPrefix(codecID, "A_AAC"):
		return AudioAAC
	case codecID == "A_AC3" || codecID == "A_AC3/BSID9" || codecID == "A_AC3/BSID10":
		return AudioAC3
	case codecID == "A_EAC3":
		return AudioEAC3
	case strings.HasPrefix(codecID, "A_DTS"):
		return AudioDTS
	case codecID == "A_TRUEHD" || codecID == "A_MLP":
		return AudioTrueHD
	case codecID == "A_FLAC":
		return AudioFLAC
	case codecID == "A_OPUS":
		return AudioOpus
	case codecID == "A_MPEG/L3":
		return AudioMP3
	case codecID == "A_VORBIS":
		return AudioVorbis
	case strings.HasPrefix(codecID, "A_PCM"):
		return AudioPCM
	}
	return AudioOther
}

// SubtitleKindFromMatroska maps a Matroska CodecID (S_…) to how the track is drawn.
func SubtitleKindFromMatroska(codecID string) SubtitleKind {
	switch codecID {
	case "S_TEXT/UTF8", "S_TEXT/ASCII", "S_TEXT/WEBVTT":
		return SubtitleText
	case "S_TEXT/ASS", "S_TEXT/SSA", "S_ASS", "S_SSA":
		return SubtitleASS
	case "S_HDMV/PGS", "S_VOBSUB", "S_DVBSUB":
		return SubtitleImage
	}
	return SubtitleOther
}
