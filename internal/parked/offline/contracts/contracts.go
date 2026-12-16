// Package contracts is what a future offline mode must offer (the feature is parked, see
// ../README.md): the OfflineMode interface and the types its routes returned, with the same names
// and JSON, so the generated TypeScript types (Local_*) don't change.
package contracts

import (
	"context"
	"seanime/internal/modules/catalog/contracts/anilist"
)

// OfflineMode keeps chosen anime and manga (list entries, metadata, images, downloaded chapters)
// on the server so they can be browsed and tracked without internet, then sends the changes to
// AniList when back online.
type OfflineMode interface {
	// SetOffline turns offline mode on or off.
	SetOffline(ctx context.Context, enabled bool) error
	// TrackedMedia lists the anime and manga kept offline.
	TrackedMedia(ctx context.Context) ([]*TrackedMediaItem, error)
	// Track and Untrack add or remove an anime ("anime") or manga ("manga").
	Track(ctx context.Context, mediaID int, kind string) error
	Untrack(ctx context.Context, mediaID int, kind string) error
	// Synchronize refreshes the offline copies; QueueState says what is being refreshed.
	Synchronize(ctx context.Context) error
	QueueState(ctx context.Context) (*QueueState, error)
	// SendChangesToAnilist sends the progress made offline to AniList.
	SendChangesToAnilist(ctx context.Context) error
}

type (
	TrackedMediaItem struct {
		MediaId    int                     `json:"mediaId"`
		Type       string                  `json:"type"`
		AnimeEntry *anilist.AnimeListEntry `json:"animeEntry,omitempty"`
		MangaEntry *anilist.MangaListEntry `json:"mangaEntry,omitempty"`
	}

	QueueState struct {
		AnimeTasks map[int]*QueueMediaTask `json:"animeTasks"`
		MangaTasks map[int]*QueueMediaTask `json:"mangaTasks"`
	}

	QueueMediaTask struct {
		MediaId int    `json:"mediaId"`
		Image   string `json:"image"`
		Title   string `json:"title"`
		Type    string `json:"type"`
	}
)
