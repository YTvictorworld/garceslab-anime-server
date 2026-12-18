package models

import "strings"

// WithDefaultExecutablePaths returns a copy of the settings with the ffmpeg and ffprobe paths
// cleaned (spaces and quotes trimmed) and set to "ffmpeg" and "ffprobe" when empty (nil for nil).
// It doesn't change s: a settings value can be shared by other readers (#205). It was
// mediastream.WithDefaultExecutablePaths; refactor step S-15 (d) moved it here, next to the
// settings, because core (the settings cache) and the playback module's transcoder both use it.
func (s *MediastreamSettings) WithDefaultExecutablePaths() *MediastreamSettings {
	if s == nil {
		return nil
	}
	next := *s

	next.FfmpegPath = strings.TrimSpace(strings.Trim(next.FfmpegPath, "\""))
	if next.FfmpegPath == "" {
		next.FfmpegPath = "ffmpeg"
	}

	next.FfprobePath = strings.TrimSpace(strings.Trim(next.FfprobePath, "\""))
	if next.FfprobePath == "" {
		next.FfprobePath = "ffprobe"
	}

	return &next
}
