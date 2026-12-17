package importer

import lists "seanime/internal/modules/library/contracts/lists"

// The contract's types, constants and errors under their old names, so the importer's files read
// as before the move (refactor step S-17d). Legacy code imports the contract, not these.
type (
	AnilistFavourites      = lists.AnilistFavourites
	AnimeCollectionFetcher = lists.AnimeCollectionFetcher
	FavouritesFetcher      = lists.FavouritesFetcher
	AccountFetcher         = lists.AccountFetcher
	AnilistSources         = lists.AnilistSources
	AnilistImportOptions   = lists.AnilistImportOptions
)

// MaxImportEntries caps an import.
const MaxImportEntries = lists.MaxImportEntries

var (
	ErrInvalidUsername = lists.ErrInvalidUsername
	ErrListUnavailable = lists.ErrListUnavailable
	ErrInvalidFile     = lists.ErrInvalidFile
	ErrNothingToImport = lists.ErrNothingToImport
	ErrInvalidToken    = lists.ErrInvalidToken
)
