package cassette

import (
	"seanime/internal/modules/playback/infrastructure/transcoder/videofile"
	"time"
)

// defaultFfmpegWaitDelay bounds how long reaping a killed ffmpeg may wait for output a child of
// it still holds (exec.Cmd.WaitDelay).
const defaultFfmpegWaitDelay = 5 * time.Second

// defaultPreviousStopLimit bounds how long a new pipeline waits for the dropped one of its quality
// or track to stop before it starts encoding anyway (an ffmpeg stuck on a hung disk never exits).
// The wait is only an optimisation (no two encoders of one quality at once; their files never
// share a name), so it is short: a killed ffmpeg normally exits within milliseconds, reaping it
// waits at most the 5 s ffmpeg wait delay for a child holding its output, and a player gives up
// on a segment well before 30 s.
const defaultPreviousStopLimit = 5 * time.Second

// HwAccelProfile holds ffmpeg flags for a hardware backend
type HwAccelProfile struct {
	// Name is the identifier for logging
	Name string `json:"name"`
	// DecodeFlags are placed before -i
	DecodeFlags []string `json:"decodeFlags"`
	// EncodeFlags are placed after -i
	EncodeFlags []string `json:"encodeFlags"`
	// ScaleFilter is a format string for width/height
	ScaleFilter string `json:"scaleFilter"`
	// NoScaleFilter used when scaling is not needed
	NoScaleFilter string `json:"noScaleFilter"`
	// ForcedIDR ensures segment boundaries align with idr frames
	ForcedIDR bool `json:"forcedIdr"`
}

// Settings holds the runtime configuration for a cassette instance
type Settings struct {
	// StreamDir is the directory where segments are written
	StreamDir string
	// HwAccel is the active hardware acceleration profile
	HwAccel HwAccelProfile
	// FfmpegPath is the path to the ffmpeg binary
	FfmpegPath string
	// FfprobePath is the path to the ffprobe binary
	FfprobePath string
	// FFprobe runs ffprobe for the keyframe fallback; it is the media information extractor's, so
	// the library's binary path is set once (nil: set on every call).
	FFprobe *videofile.FFprobe

	// ffmpegWaitDelay is defaultFfmpegWaitDelay when zero (tests make it longer).
	ffmpegWaitDelay time.Duration
	// previousStopLimit is defaultPreviousStopLimit when zero (tests change it). It is read when a
	// pipeline is made.
	previousStopLimit time.Duration
}

func (s *Settings) previousStopWait() time.Duration {
	if s.previousStopLimit > 0 {
		return s.previousStopLimit
	}
	return defaultPreviousStopLimit
}

func (s *Settings) waitDelay() time.Duration {
	if s.ffmpegWaitDelay > 0 {
		return s.ffmpegWaitDelay
	}
	return defaultFfmpegWaitDelay
}
