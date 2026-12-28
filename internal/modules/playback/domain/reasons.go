package domain

import "fmt"

// The reasons of a playback decision, in plain words (plan #100, §3.4): the player shows them in
// "Playback info", the start's "choosing the path" state shows the first one, and the server
// logs them. They never name a file, a link or a service.

func reasonDirect() string { return "This device plays the file as it is" }

func reasonRemuxContainer(c Container) string {
	return fmt.Sprintf("This device can't open %s files; the server repackages the video and audio without converting them", c.displayName())
}

func reasonRemuxAudioTrack() string {
	return "This device plays only the first audio track of a file; the server repackages it so the chosen track plays"
}

func reasonRemux() string {
	return "The server repackages the video and audio without converting them"
}

func reasonAudio(a AudioStream, p ClientProfile) string {
	if !p.PlaysAudio(a.Codec, a.Channels) {
		return fmt.Sprintf("The audio is %s; the server converts it to AAC", audioLabel(a))
	}
	return fmt.Sprintf("The audio is %s, which the server can't repackage for this device; it converts it to AAC", audioLabel(a))
}

func reasonVideoUnplayable(v *VideoStream) string {
	return fmt.Sprintf("This device can't play %s video; the server converts it to H.264", videoLabel(v))
}

func reasonVideoUnreadable() string {
	return "The server couldn't read this video's format, so it converts it to H.264 to be sure it plays"
}

func reasonVideoNotCopyable(v *VideoStream) string {
	return fmt.Sprintf("This device can't play %s video repackaged by the server; the server converts it to H.264", videoLabel(v))
}

func reasonVideoTooTall(v *VideoStream, height int) string {
	return fmt.Sprintf("The video is %dp, more than this device shows; the server converts it to %dp", v.Height, height)
}

func reasonNoSeekIndex() string {
	return "This file has no seek index the server can use to copy the video; the server converts it instead"
}

func reasonConvert() string { return "The server converts the video" }

func reasonQualityChosen(q Quality) string {
	if q == QualityAuto {
		return "Auto quality chosen; the server converts the video"
	}
	return fmt.Sprintf("%s chosen; the server converts the video", q)
}

func reasonAutoOriginal(known bool) string {
	if known {
		return "Auto quality chosen; the connection is fast enough for the original, so the server repackages it without converting"
	}
	return "Auto quality chosen; the connection's speed isn't known yet, so the original plays first and a lower quality follows if it stalls"
}

func reasonAutoStalled() string {
	return "Auto quality chosen; the original stalled on this connection, so the server converts the video"
}

func reasonTierNotOffered(asked, got Quality, byDevice bool) string {
	if byDevice {
		return fmt.Sprintf("This device shows up to %s, so %s isn't offered; it plays at %s", got, asked, got)
	}
	return fmt.Sprintf("This release is smaller than %s, so it plays at %s", asked, got)
}

func reasonNoTiers(canConvert bool) string {
	if !canConvert {
		return "This device can't play the server's converted video, so it plays at the original quality"
	}
	return "This release is smaller than 480p, so lower qualities aren't offered; it plays at the original quality"
}

func reasonImageSubtitles() string {
	return "This device can't draw image subtitles; they are shown as text once the server has recognised them"
}

// audioLabel is "DTS 5.1", "FLAC 7.1", "AAC" (stereo isn't said), "MP3 mono".
func audioLabel(a AudioStream) string {
	switch {
	case a.Channels == 1:
		return a.Codec.displayName() + " mono"
	case a.Channels == 6:
		return a.Codec.displayName() + " 5.1"
	case a.Channels == 8:
		return a.Codec.displayName() + " 7.1"
	case a.Channels > 2:
		return fmt.Sprintf("%s with %d channels", a.Codec.displayName(), a.Channels)
	}
	return a.Codec.displayName()
}

// videoLabel is "HEVC 10-bit", "H.264" (8-bit isn't said), "AV1 12-bit".
func videoLabel(v *VideoStream) string {
	if v.BitDepth > 8 {
		return fmt.Sprintf("%s %d-bit", v.Codec.displayName(), v.BitDepth)
	}
	if v.Codec == VideoH264 && v.Profile == ProfileH264High444 {
		return "H.264 4:4:4"
	}
	if v.Codec == VideoH264 && v.Profile == ProfileH264High422 {
		return "H.264 4:2:2"
	}
	return v.Codec.displayName()
}

// displayName is how a codec is written in a reason shown to the person ("The audio is DTS 5.1").
func (c AudioCodec) displayName() string {
	switch c {
	case AudioAAC:
		return "AAC"
	case AudioAC3:
		return "AC-3"
	case AudioEAC3:
		return "E-AC-3"
	case AudioDTS:
		return "DTS"
	case AudioTrueHD:
		return "TrueHD"
	case AudioFLAC:
		return "FLAC"
	case AudioOpus:
		return "Opus"
	case AudioMP3:
		return "MP3"
	case AudioVorbis:
		return "Vorbis"
	case AudioPCM:
		return "PCM"
	}
	return "an unknown format"
}

func (c VideoCodec) displayName() string {
	switch c {
	case VideoH264:
		return "H.264"
	case VideoHEVC:
		return "HEVC"
	case VideoAV1:
		return "AV1"
	case VideoVP9:
		return "VP9"
	case VideoVP8:
		return "VP8"
	case VideoMPEG2:
		return "MPEG-2"
	}
	return "an unknown format"
}

func (c Container) displayName() string {
	switch c {
	case ContainerMatroska:
		return "MKV"
	case ContainerWebM:
		return "WebM"
	case ContainerMP4:
		return "MP4"
	case ContainerHLSTS:
		return "HLS"
	}
	return "these"
}
