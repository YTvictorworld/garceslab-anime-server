// Package history has the shape of a profile's watch history rows in a profile export
// (watch_history and episode_progress of profiles.db, owned by the library module; refactor step
// S-17c, was internal/profiles/history). The TypeScript names keep no prefix.
package history

// WatchHistoryRow is a row of watch_history: the last episode of a media.
type WatchHistoryRow struct {
	ProfileID     int64   `json:"-"`
	MediaID       int     `json:"mediaId"`
	EpisodeNumber int     `json:"episodeNumber"`
	Kind          string  `json:"kind"`
	Filepath      *string `json:"filepath,omitempty"`
	PositionSec   float64 `json:"positionSec"`
	Duration      float64 `json:"duration"`
	TimeAdded     int64   `json:"timeAdded"`
	TimeUpdated   int64   `json:"timeUpdated"`
}

// EpisodeProgressRow is a row of episode_progress: the position in one episode.
type EpisodeProgressRow struct {
	ProfileID     int64   `json:"-"`
	MediaID       int     `json:"mediaId"`
	EpisodeNumber int     `json:"episodeNumber"`
	PositionSec   float64 `json:"positionSec"`
	Duration      float64 `json:"duration"`
	Completed     bool    `json:"completed"`
	UpdatedAt     int64   `json:"updatedAt"`
}
