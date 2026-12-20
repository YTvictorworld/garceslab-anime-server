// Package contracts is what a future desktop media player integration must offer (the feature is
// parked, see ../README.md): the Player port that mpv, VLC, MPC-HC and IINA were adapters of, the
// playback status they reported, and the hook events the media player repository fired (still
// defined in the hook manager, extensions/contracts/hook, so plugins that register them keep loading; they never fire).
package contracts

import "context"

// Player is a desktop media player on the server's computer, controlled by the server: it opens a
// local file or a stream URL, and reports where the playback is so the server can track progress.
type Player interface {
	// Start launches the player (VLC and MPC-HC had to be running before they could be controlled).
	Start(ctx context.Context) error
	// Play opens a local file; Append queues one after the current file (playlists).
	Play(ctx context.Context, path string) error
	Append(ctx context.Context, path string) error
	// Stream opens a stream URL with a window title.
	Stream(ctx context.Context, url string, windowTitle string) error
	Pause(ctx context.Context) error
	Resume(ctx context.Context) error
	SeekTo(ctx context.Context, seconds float64) error
	Stop(ctx context.Context) error
	// Status is where the playback is now; ok is false when nothing is playing.
	Status(ctx context.Context) (status *PlaybackStatus, ok bool, err error)
}

// ManualTracking followed the progress of an episode played outside the server (an external
// player link opened on the user's device): the server counted the time itself and, at the end,
// asked the user to update the progress. Garceslab Anime's own per-device tracking of direct
// play (internal/profiles/sessions) is not part of it and still works.
type ManualTracking interface {
	Start(ctx context.Context, clientID string, mediaID int, episodeNumber int) error
	// SyncProgress saves the tracked episode as watched and ends the tracking.
	SyncProgress(ctx context.Context) (mediaID int, err error)
	Cancel(ctx context.Context) error
}

// PlaybackType is what the player is playing.
type PlaybackType string

const (
	PlaybackTypeFile   PlaybackType = "file"
	PlaybackTypeStream PlaybackType = "stream"
)

// PlaybackStatus is what a desktop media player reported (internal/mediaplayers/mediaplayer
// before it was parked).
type PlaybackStatus struct {
	// CompletionPercentage (not actually a percentage, but a float between 0 and 1)
	CompletionPercentage float64 `json:"completionPercentage"`
	Playing              bool    `json:"playing"`
	Filename             string  `json:"filename"`
	Path                 string  `json:"path"`
	Duration             int     `json:"duration"` // in ms
	Filepath             string  `json:"filepath"`

	CurrentTimeInSeconds float64 `json:"currentTimeInSeconds"` // in seconds
	DurationInSeconds    float64 `json:"durationInSeconds"`    // in seconds

	PlaybackType PlaybackType `json:"playbackType"` // "file", "stream"
}
