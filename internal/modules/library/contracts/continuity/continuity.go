// Package continuity is the library module's contract for the watch history: "continue watching"
// and the resume position of an episode (refactor step S-17c; was internal/continuity). Legacy
// code (the players, the handlers, the plugins) uses the Manager interface and these types; the
// implementation is in the module's application/continuity. The TypeScript names keep the
// Continuity_ prefix.
package continuity

import (
	"context"
	"time"
)

const (
	OnlinestreamKind   Kind = "onlinestream"
	MediastreamKind    Kind = "mediastream"
	ExternalPlayerKind Kind = "external_player"
)

const (
	// MaxWatchHistoryItems is how many media the history keeps; the oldest goes first.
	MaxWatchHistoryItems = 100
	// IgnoreRatioThreshold: an item watched to this ratio of its duration or more counts as
	// finished, and is not offered to resume.
	IgnoreRatioThreshold = 0.9
)

type (
	// ExternalPlayerEpisodeDetails is used to store the episode details when using an external player.
	// Since the media player module only cares about the filepath, the PlaybackManager will store the episode number and media id here when playback starts.
	ExternalPlayerEpisodeDetails struct {
		EpisodeNumber int    `json:"episodeNumber"`
		MediaId       int    `json:"mediaId"`
		Filepath      string `json:"filepath"`
	}

	Settings struct {
		WatchContinuityEnabled bool
	}

	Kind string
)

type (
	// WatchHistory is a map of WatchHistoryItem.
	// The key is the WatchHistoryItem.MediaId.
	WatchHistory map[int]*WatchHistoryItem

	// WatchHistoryItem are stored in the file cache.
	// The history is used to resume playback from the last known position.
	// Item.MediaId and Item.EpisodeNumber are used to identify the media and episode.
	// Only one Item per MediaId should exist in the history.
	WatchHistoryItem struct {
		Kind Kind `json:"kind"`
		// Used for MediastreamKind and ExternalPlayerKind.
		Filepath      string `json:"filepath"`
		MediaId       int    `json:"mediaId"`
		EpisodeNumber int    `json:"episodeNumber"`
		// The current playback time in seconds.
		// Used to determine when to remove the item from the history.
		CurrentTime float64 `json:"currentTime"`
		// The duration of the media in seconds.
		Duration float64 `json:"duration"`
		// Timestamp of when the item was added to the history.
		TimeAdded time.Time `json:"timeAdded"`
		// TimeAdded is used in conjunction with TimeUpdated
		// Timestamp of when the item was last updated.
		// Used to determine when to remove the item from the history (First in, first out).
		TimeUpdated time.Time `json:"timeUpdated"`
	}

	WatchHistoryItemResponse struct {
		Item  *WatchHistoryItem `json:"item"`
		Found bool              `json:"found"`
	}

	UpdateWatchHistoryItemOptions struct {
		CurrentTime   float64 `json:"currentTime"`
		Duration      float64 `json:"duration"`
		MediaId       int     `json:"mediaId"`
		EpisodeNumber int     `json:"episodeNumber"`
		Filepath      string  `json:"filepath,omitempty"`
		Kind          Kind    `json:"kind"`
	}
)

// HistoryStore stores the watch history. The profile (if any) travels in ctx.
type HistoryStore interface {
	All(ctx context.Context) (map[int]*WatchHistoryItem, error)
	Get(ctx context.Context, mediaId int) (*WatchHistoryItem, bool, error)
	Set(ctx context.Context, item *WatchHistoryItem) error
	Delete(ctx context.Context, mediaId int) error
	// Trim removes the oldest item when there are more than max.
	Trim(ctx context.Context, max int) error
}

// Manager is the watch history and its settings. The *Ctx methods carry the profile in ctx; the
// others use the background context (the profile that owns the playback).
type Manager interface {
	// SetSettings should be called after building the manager.
	SetSettings(settings *Settings)
	// GetSettings returns the settings of the playback owner (or the global ones).
	GetSettings() *Settings
	// GetSettingsCtx returns the continuity settings for the profile in ctx.
	GetSettingsCtx(ctx context.Context) *Settings
	// SetHistoryStore replaces the watch history storage. background returns the context used
	// by the calls that have none (server-side players); settings, if set, returns the
	// continuity settings for a context (per-profile "watch continuity" switch).
	SetHistoryStore(store HistoryStore, background func() context.Context, settings func(ctx context.Context) *Settings)

	GetWatchHistory() WatchHistory
	GetWatchHistoryCtx(ctx context.Context) WatchHistory
	GetWatchHistoryItem(mediaId int) *WatchHistoryItemResponse
	GetWatchHistoryItemCtx(ctx context.Context, mediaId int) *WatchHistoryItemResponse
	UpdateWatchHistoryItem(opts *UpdateWatchHistoryItemOptions) error
	UpdateWatchHistoryItemCtx(ctx context.Context, opts *UpdateWatchHistoryItemOptions) error
	DeleteWatchHistoryItem(mediaId int) error
	DeleteWatchHistoryItemCtx(ctx context.Context, mediaId int) error

	// The external (desktop) players.
	SetExternalPlayerEpisodeDetails(details *ExternalPlayerEpisodeDetails)
	// GetExternalPlayerEpisodeWatchHistoryItem is called before launching the external player to
	// get the last known position. Unlike GetWatchHistoryItem, it checks the episode number.
	GetExternalPlayerEpisodeWatchHistoryItem(path string, isStream bool, episode, mediaId int) *WatchHistoryItemResponse
	UpdateExternalPlayerEpisodeWatchHistoryItem(currentTime, duration float64)
}
