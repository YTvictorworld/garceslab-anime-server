package contracts

import "context"

// MediaSnapshot is a row of the catalog's media_snapshots table in profiles.db: the last AniList
// answer for a media (Payload, JSON), shared by every profile.
type MediaSnapshot struct {
	MediaID     int
	MediaType   string
	MediaStatus *string
	Payload     string
	FetchedAt   int64
}

// MediaSnapshots reads and writes media_snapshots (the catalog's infrastructure). The shared
// metadata service of the profiles (internal/profiles/metadata) keeps its snapshots there.
type MediaSnapshots interface {
	// SaveSnapshots adds rows, replacing the type, status, payload and fetch time of the media
	// that already have one.
	SaveSnapshots(ctx context.Context, rows []MediaSnapshot) error
	// LoadAnimeSnapshots returns the anime snapshots of ids, by media id (the ids without one are
	// missing).
	LoadAnimeSnapshots(ctx context.Context, ids []int) (map[int]MediaSnapshot, error)
	// HasSnapshot reports whether a media has a snapshot.
	HasSnapshot(ctx context.Context, id int) bool
}
