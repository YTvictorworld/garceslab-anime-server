// Package contracts is what the API and other modules may use from the catalog module: the
// Catalog, and in its sub-packages the AniList types (anilist), the episode metadata types
// (metadata) and the Platform interface with its hook events (platform).
package contracts

import "context"

// Catalog answers what the catalog knows about an anime. It grows as modules need more (the
// episode durations, ...).
type Catalog interface {
	// MalID returns the MyAnimeList id of an AniList anime (0 when it has none or isn't found)
	// and its AniList status ("RELEASING", "FINISHED", ...; "" when unknown). It asks the AniList
	// platform in use at the time of the call (cached by the platform).
	MalID(ctx context.Context, mediaID int) (malID int, status string, err error)
}
