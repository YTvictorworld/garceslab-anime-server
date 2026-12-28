package cassette

import (
	"errors"
	"fmt"

	"seanime/internal/modules/playback/domain"
	"seanime/internal/modules/playback/infrastructure/transcoder/videofile"
)

// The repackaging paths for debrid streams (plan #100, step 7): the decision's remux and audio
// paths become a copy session whose segments start on the keyframes the file's Cues index, read
// from the loopback source, so no ffprobe reads the whole file over the network.

// ErrNotACopyPath is returned by CopySource for a decision that doesn't copy the video.
var ErrNotACopyPath = errors.New("cassette: the decision doesn't copy the video")

// ErrBadSessionKey is returned by CopySource for a key that can't name a folder.
var ErrBadSessionKey = errors.New("cassette: a session key is 1 to 64 letters, digits, \"-\" or \"_\"")

// ErrNoCueKeyframes is returned by CopySource for a file whose Cues can't place the segments.
var ErrNoCueKeyframes = errors.New("cassette: the file's Cues don't index the video densely enough to copy it")

// CopySource builds the cassette source of a remux or audio decision: key is the playback
// session's id (it also names the session's folder), input the loopback URL of its file.
func CopySource(key SessionKey, input string, src domain.Source, d domain.Decision) (Source, error) {
	if d.Path != domain.PathRemux && d.Path != domain.PathAudio {
		return Source{}, ErrNotACopyPath
	}
	if !safeKey(key) {
		return Source{}, ErrBadSessionKey // it names the session's folder
	}
	if src.Video == nil {
		return Source{}, domain.ErrNoVideo
	}
	keyframes := cueKeyframes(src.Seek)
	if !src.Seek.VideoKeyframes || len(keyframes) == 0 {
		return Source{}, ErrNoCueKeyframes
	}
	info := MediaInfoFromSource(src)
	plan := &CopyPlan{Audio: map[int32]AudioTranscodeDecision{}}
	if d.Audio.Action == domain.ActionCopy || d.Audio.Action == domain.ActionEncode {
		idx, ok := AudioIndexOf(src, d.Audio.Track)
		if !ok {
			return Source{}, fmt.Errorf("%w: audio track %d", domain.ErrUnknownAudioTrack, d.Audio.Track)
		}
		plan.Audio[idx] = audioDecision(d.Audio)
		PreferAudio(info, idx, d.Audio.Chosen)
	}
	return Source{
		Key:       key,
		Input:     input,
		Hash:      string(key),
		MediaInfo: info,
		Remote:    true,
		Keyframes: keyframes,
		Copy:      plan,
	}, nil
}

// cueKeyframes are the indexed video keyframes in seconds, starting at 0 (a file's first
// keyframe is at its start; a first cue a little later still begins the first segment at 0).
func cueKeyframes(idx domain.SeekIndex) []float64 {
	out := make([]float64, 0, len(idx.VideoCueTimes)+1)
	for _, t := range idx.VideoCueTimes {
		out = append(out, t.Seconds())
	}
	if len(out) > 0 && out[0] > 0 {
		out = append([]float64{0}, out...)
	}
	return out
}

func audioDecision(a domain.AudioPlan) AudioTranscodeDecision {
	if a.Action == domain.ActionCopy {
		return AudioTranscodeDecision{Copy: true, Codec: "copy", Channels: fmt.Sprint(max(a.Channels, 2))}
	}
	return AudioTranscodeDecision{
		Codec:    "aac",
		Bitrate:  fmt.Sprintf("%dk", a.BitrateKbps),
		Channels: fmt.Sprint(a.Channels),
	}
}

// AudioIndexOf returns the audio stream index (ffmpeg's a:N, the position among the audio
// tracks) of a Matroska audio track number.
func AudioIndexOf(src domain.Source, track int64) (int32, bool) {
	for i, a := range src.Audio {
		if a.Track == track {
			return int32(i), true
		}
	}
	return 0, false
}

// MediaInfoFromSource is the transcoder's media information of a file described from its
// Matroska header (instead of ffprobe's).
func MediaInfoFromSource(src domain.Source) *videofile.MediaInfo {
	info := &videofile.MediaInfo{
		Duration:  float32(src.Duration.Seconds()),
		Container: strPtr("matroska"),
	}
	if v := src.Video; v != nil {
		pixFmt := "yuv420p"
		if v.BitDepth > 8 {
			pixFmt = fmt.Sprintf("yuv420p%dle", v.BitDepth)
		}
		video := &videofile.Video{
			Codec:   string(v.Codec),
			Width:   uint32(max(v.Width, 0)),
			Height:  uint32(max(v.Height, 0)),
			Bitrate: uint32(max(src.BitrateKbps, 0)) * 1000,
			PixFmt:  pixFmt,
		}
		if v.CodecString != "" {
			video.MimeCodec = strPtr(v.CodecString)
		}
		info.Video = video
		info.Videos = []videofile.Video{*video}
	}
	for i, a := range src.Audio {
		audio := videofile.Audio{
			Index:     uint32(i),
			Codec:     string(a.Codec),
			Channels:  uint32(max(a.Channels, 0)),
			IsDefault: a.Default,
		}
		if a.Language != "" {
			audio.Language = strPtr(a.Language)
		}
		if a.Name != "" {
			audio.Title = strPtr(a.Name)
		}
		info.Audios = append(info.Audios, audio)
	}
	return info
}

func strPtr(s string) *string { return &s }

// PreferAudio makes the session's chosen audio (HLS index idx) the master playlist's default and
// first rendition: players start on DEFAULT=YES (or the first one), so marking the file's own
// default there made an audio track picked in the player (a new session with another track)
// play the file's default anyway (#376 review). The others stay listed after it. chosen: the viewer
// picked it, so it is also the only rendition marked AUTOSELECT=YES (a player's own language rule
// must not switch away from it).
func PreferAudio(info *videofile.MediaInfo, idx int32, chosen bool) {
	if info == nil {
		return
	}
	pos := -1
	for i := range info.Audios {
		info.Audios[i].IsDefault = int32(info.Audios[i].Index) == idx
		info.Audios[i].Chosen = chosen && info.Audios[i].IsDefault
		if info.Audios[i].IsDefault {
			pos = i
		}
	}
	if pos > 0 {
		chosen := info.Audios[pos]
		copy(info.Audios[1:pos+1], info.Audios[:pos])
		info.Audios[0] = chosen
	}
}

// safeKey reports whether a session key can name a folder: 1 to 64 letters, digits, "-", "_".
func safeKey(key SessionKey) bool {
	if len(key) == 0 || len(key) > 64 {
		return false
	}
	for _, c := range key {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}
