package lists

import (
	"context"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/modules/library/contracts/history"
)

// Lists routes every platform call to the list of the profile in the context. Without a profile,
// metadata reads go to the shared anonymous metadata, collection reads are empty and writes fail
// with a PROFILE_REQUIRED error, so nothing is ever written to the wrong profile.
type Lists interface {
	platform.Platform
	// For returns the list of a profile (nil for a profile id <= 0).
	For(profileID int64) ProfileList
	// ForgetProfile drops the cached list of a deleted profile.
	ForgetProfile(profileID int64)
	// UnionAnimeCollection merges the lists of every profile that isn't in the trash, for the
	// server-wide features: each media appears once, in its most "active" status.
	UnionAnimeCollection(ctx context.Context) (*anilist.AnimeCollection, error)
	// LanePlatform is these lists for the server-side playback: withCtx adds the profile that
	// owns the playback lane to contexts that have no profile.
	LanePlatform(withCtx func(ctx context.Context) context.Context) platform.Platform
	// PublicAnimeCollection reads the public anime list of an AniList user, anonymously.
	PublicAnimeCollection(ctx context.Context, userName string) (*anilist.AnimeCollection, error)
}

// ProfileList is one profile's list: the platform of that profile plus the list features
// AniList has and the upstream platform doesn't (favourites, custom lists, the entry editor,
// the activity log), and the imports and exports.
type ProfileList interface {
	platform.Platform
	ProfileID() int64

	// Favourites returns the favourites of a kind ("" = every kind) in their order.
	Favourites(ctx context.Context, kind string) ([]*ProfileFavourite, error)
	AddFavourite(ctx context.Context, kind string, refID int) error
	RemoveFavourite(ctx context.Context, kind string, refID int) error

	CustomLists(ctx context.Context) ([]*ProfileCustomList, error)
	CreateCustomList(ctx context.Context, name string) (int64, error)
	DeleteCustomList(ctx context.Context, listID int64) error
	SetInCustomList(ctx context.Context, listID int64, mediaID int, in bool) error
	UpdateCustomList(ctx context.Context, listID int64, name *string, position *int) error

	// EntryDetails returns the entry of a media with every editable field (ErrMediaNotFound
	// if it isn't in the list).
	EntryDetails(ctx context.Context, mediaID int) (*ProfileEntryDetails, error)
	EditEntry(ctx context.Context, mediaID int, edit ProfileEntryEdit) error
	// RecentlyWatched returns the most recently watched media, newest first.
	RecentlyWatched(ctx context.Context, limit int) ([]*ProfileRecentlyWatched, error)
	// Activity returns the latest rows of the activity log, newest first.
	Activity(ctx context.Context, limit int) ([]*ProfileActivity, error)
	// MarkWatchingOnStart is the native auto-watching, run when an episode starts.
	MarkWatchingOnStart(ctx context.Context, mediaID int, episode int, opts MarkWatchingOptions) (WatchingAction, error)

	// ImportAnilist imports an AniList anime list (public by user name, or private with a
	// token) and optionally the user's favourites.
	ImportAnilist(ctx context.Context, opts AnilistImportOptions) (*ProfileImportResult, error)
	// ImportCollection imports an AniList-shaped anime collection.
	ImportCollection(ctx context.Context, col *anilist.AnimeCollection, mode ImportMode, source string) (*ProfileImportResult, error)
	// Import writes entries into the list, with an "imported" activity row per written entry.
	Import(ctx context.Context, entries []ProfileImportEntry, mode ImportMode, source string) (*ProfileImportResult, error)
	// ImportFavourites adds favourites (replace: the kinds present are replaced).
	ImportFavourites(ctx context.Context, favs []ProfileFavourite, mode ImportMode) (int, error)
	// ImportHistory writes the watch history and episode progress of a profile export.
	ImportHistory(ctx context.Context, watchHistory []history.WatchHistoryRow, episodeProgress []history.EpisodeProgressRow, mode ImportMode) error
	// ExportLibrary returns everything of the profile's library that goes in a profile export.
	ExportLibrary(ctx context.Context) (*LibraryExport, error)
}
