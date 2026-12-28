package cassette

import (
	"context"
	"errors"

	"seanime/internal/modules/playback/infrastructure/transcoder/videofile"
)

// ErrRemoteNeedsKeyframes is a remote source without Keyframes: its session never runs ffprobe
// over the network to find them.
var ErrRemoteNeedsKeyframes = errors.New("cassette: a remote source needs its keyframes")

// ErrSessionClosed is a request for a session CloseSession ended: a late request (a player still
// asking for a segment) must not start the session again with an input that no longer works.
var ErrSessionClosed = errors.New("cassette: this session was closed")

// SessionKey names a transcode session. Several people can each have their own session at once
// (plan #100, step 5): a session is found by its key, not by the one file being played, and
// ending one doesn't touch the others.
type SessionKey string

// Source is what a session transcodes.
type Source struct {
	// Key names the session: the same key reaches the same session.
	Key SessionKey
	// Input is what ffmpeg reads (-i): a local file's path, or a URL.
	Input string
	// Hash names the session's segment folder and its keyframe cache entry. Two live sessions
	// must not share it (a session's end removes its folder): a local file's content hash is
	// unique per file key, and a remote stream's session uses its own random id.
	Hash      string
	MediaInfo *videofile.MediaInfo
	// Remote is true when Input is a URL read over HTTP (the server's loopback source of a
	// debrid stream, plan #100 step 6): ffmpeg then reconnects after a dropped connection and
	// may only use HTTP over TCP and the video container formats.
	Remote bool
	// Keyframes, when set, are the video's keyframe times in seconds (from the file's Cues),
	// first at 0: the session's segments start on them, and no ffprobe reads the file to find
	// them (a whole download for a remote file).
	Keyframes []float64
	// Copy, when set, makes a copy session (the repackaging paths): only the original quality,
	// its video copied whatever the codec (the caller checked the device plays it from HLS), and
	// the audio sent as the plan says.
	Copy *CopyPlan
	// Encode, when set, makes a converted session (the converted path, plan #100 §4): its video
	// encoded by Encode.Encoder at each of Encode.Tiers, on fixed SegmentSeconds segments (give
	// FixedKeyframes as Keyframes).
	Encode *EncodePlan
}

// EncodePlan says how a converted session encodes.
type EncodePlan struct {
	Encoder VideoEncoder
	Input   EncodeInput
	// Tiers are the outputs, best first (their Quality names the playlist: "1080p", "original").
	Tiers []EncodeTier
	// Audio is as CopyPlan.Audio.
	Audio map[int32]AudioTranscodeDecision
	// BeforeProcess, when set, runs before each ffmpeg of the session starts (the conversion
	// budget's video-memory check, §4.4); an error stops that ffmpeg from starting.
	BeforeProcess func(ctx context.Context) error
}

// tier returns the plan's tier of quality q.
func (p *EncodePlan) tier(q Quality) (EncodeTier, bool) {
	for _, t := range p.Tiers {
		if t.Quality == q {
			return t, true
		}
	}
	return EncodeTier{}, false
}

// CopyPlan says how a copy session sends its audio.
type CopyPlan struct {
	// Audio holds, per audio stream index (ffmpeg's a:N), whether it is copied or converted;
	// a stream not listed is copied when it is AAC and converted to AAC otherwise.
	Audio map[int32]AudioTranscodeDecision
}

// fileKey is the session key of a local file: one session per file path, as before sessions had
// keys.
func fileKey(path string) SessionKey {
	return SessionKey("file:" + path)
}

// FileSource is the source of a local file: the transcoder's routes for local files (one session
// per file path) use it.
func FileSource(path, hash string, info *videofile.MediaInfo) Source {
	return Source{Key: fileKey(path), Input: path, Hash: hash, MediaInfo: info}
}

// remoteInputArgs are ffmpeg's input options for a remote source: reconnect after a dropped
// connection (the loopback source answers ranged requests, so ffmpeg resumes where it was), and
// accept only HTTP over TCP and the video container formats, so a crafted file can't make ffmpeg
// open another protocol or a playlist.
func remoteInputArgs(remote bool) []string {
	if !remote {
		return nil
	}
	return []string{
		"-reconnect", "1",
		"-reconnect_on_network_error", "1",
		"-reconnect_delay_max", "5",
		"-protocol_whitelist", "http,tcp",
		"-format_whitelist", "matroska,webm,mov,mp4,m4a,3gp,3g2,mj2",
	}
}

// loopbackEnv is videofile.LoopbackSafeEnv: the environment of an ffmpeg or ffprobe that
// reads input.
func loopbackEnv(input string) []string { return videofile.LoopbackSafeEnv(input) }

// ladderFor is the session's quality ladder: a copy session's is the original quality alone,
// copied.
func ladderFor(src Source) []QualityLadderEntry {
	if src.Encode != nil {
		out := make([]QualityLadderEntry, 0, len(src.Encode.Tiers))
		for _, t := range src.Encode.Tiers {
			out = append(out, QualityLadderEntry{
				Quality: t.Quality, Width: int32(t.Width), Height: int32(t.Height), NeedsTranscode: true,
				AvgBitrate: uint32(t.VideoKbps) * 1000, MaxBitrate: uint32(t.MaxKbps) * 1000,
			})
		}
		return out
	}
	if src.Copy == nil {
		return BuildQualityLadder(src.MediaInfo)
	}
	if src.MediaInfo == nil || src.MediaInfo.Video == nil {
		return nil
	}
	return []QualityLadderEntry{{
		Quality:             Original,
		Width:               int32(src.MediaInfo.Video.Width),
		Height:              int32(src.MediaInfo.Video.Height),
		OriginalCanTransmux: true,
	}}
}

// completeKeyframeIndex is a finished index of known keyframes.
func completeKeyframeIndex(hash string, keyframes []float64) *KeyframeIndex {
	ki := &KeyframeIndex{Sha: hash, Keyframes: append([]float64(nil), keyframes...), IsDone: true}
	ki.ready.Add(1)
	ki.release(nil)
	return ki
}
