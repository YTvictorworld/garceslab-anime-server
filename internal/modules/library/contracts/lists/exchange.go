package lists

// The list imports and exports: the library's part of a profile export, the AniList readers of
// an import and their errors (moved from internal/profiles/importer in refactor step S-17d).

import (
	"context"
	"errors"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/library/contracts/history"
)

// MaxImportEntries caps an import.
const MaxImportEntries = 20000

var (
	ErrInvalidUsername = errors.New("PROFILE_IMPORT_INVALID_USERNAME")
	ErrListUnavailable = errors.New("PROFILE_IMPORT_LIST_UNAVAILABLE") // private or unknown user
	ErrInvalidFile     = errors.New("PROFILE_IMPORT_INVALID_FILE")
	ErrNothingToImport = errors.New("PROFILE_IMPORT_NOTHING_TO_IMPORT")
	// ErrInvalidToken: the token is malformed or AniList refused it.
	ErrInvalidToken = errors.New("PROFILE_IMPORT_INVALID_TOKEN")
)

// ProfileActivity is a row of a profile's activity log.
type ProfileActivity struct {
	ID        int64   `json:"id"`
	MediaType string  `json:"mediaType"`
	MediaID   int     `json:"mediaId"`
	Kind      string  `json:"kind"`
	Episode   *int    `json:"episode,omitempty"`
	OldValue  *string `json:"oldValue,omitempty"`
	NewValue  *string `json:"newValue,omitempty"`
	CreatedAt int64   `json:"createdAt"`
}

type ProfileExportCustomList struct {
	Name     string `json:"name"`
	MediaIDs []int  `json:"mediaIds"`
}

type ProfileExportFavourite struct {
	Kind     string `json:"kind"`
	RefID    int    `json:"refId"`
	Position int    `json:"position"`
}

type ProfileExportActivity struct {
	MediaType string  `json:"mediaType"`
	MediaID   int     `json:"mediaId"`
	Kind      string  `json:"kind"`
	Episode   *int    `json:"episode,omitempty"`
	OldValue  *string `json:"oldValue,omitempty"`
	NewValue  *string `json:"newValue,omitempty"`
	CreatedAt int64   `json:"createdAt"`
}

// LibraryExport is the library's part of a profile export: the list, the custom lists, the
// favourites, the watch history and the activity log. The profile export
// (internal/profiles/importer) adds the profile, its settings, theme and auto-select.
type LibraryExport struct {
	Entries         []ProfileImportEntry
	CustomLists     []ProfileExportCustomList
	Favourites      []ProfileExportFavourite
	WatchHistory    []history.WatchHistoryRow
	EpisodeProgress []history.EpisodeProgressRow
	Activity        []ProfileExportActivity
}

// AnilistFavourites are the ids of an AniList user's favourites, per kind.
type AnilistFavourites struct {
	Anime      []int
	Manga      []int
	Characters []int
	Staff      []int
	Studios    []int
}

// AnimeCollectionFetcher is the anonymous AniList query used for public lists.
type AnimeCollectionFetcher interface {
	AnimeCollection(ctx context.Context, userName *string) (*anilist.AnimeCollection, error)
}

// FavouritesFetcher reads the public favourites of an AniList user.
type FavouritesFetcher interface {
	UserFavourites(ctx context.Context, userName string) (*AnilistFavourites, error)
}

// AccountFetcher reads the list and favourites of the owner of a token.
type AccountFetcher interface {
	ViewerName(ctx context.Context) (string, error)
	ViewerAnimeCollection(ctx context.Context, userName string) (*anilist.AnimeCollection, error)
	ViewerFavourites(ctx context.Context) (*AnilistFavourites, error)
}

// AnilistSources are the AniList readers of an import.
type AnilistSources struct {
	Public           AnimeCollectionFetcher
	PublicFavourites FavouritesFetcher
	// NewAccount builds the reader for a token.
	NewAccount func(token string) (AccountFetcher, error)
}

// AnilistImportOptions selects what to import. With Token, the token owner's list
// (private entries included) is imported and Username is ignored.
type AnilistImportOptions struct {
	Username   string
	Token      string
	Mode       ImportMode
	Favourites bool
	// Sources replaces the module's AniList readers (tests: a fake AniList, no network).
	Sources *AnilistSources
}
