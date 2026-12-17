package localplatform

import lists "seanime/internal/modules/library/contracts/lists"

// The contract's types, constants and errors under their old names, so the platform's files read
// as before the move (refactor step S-17d). Legacy code imports the contract, not these.
type (
	ProfileEntryEdit       = lists.ProfileEntryEdit
	ProfileEntryDetails    = lists.ProfileEntryDetails
	ProfileRecentlyWatched = lists.ProfileRecentlyWatched
	ProfileCustomList      = lists.ProfileCustomList
	ImportMode             = lists.ImportMode
	ProfileImportEntry     = lists.ProfileImportEntry
	ProfileImportResult    = lists.ProfileImportResult
	WatchingAction         = lists.WatchingAction
	MarkWatchingOptions    = lists.MarkWatchingOptions
	ProfileFavourite       = lists.ProfileFavourite
	ProfileFuzzyDate       = lists.ProfileFuzzyDate
)

const (
	MaxNotesLength     = lists.MaxNotesLength
	ImportReplace      = lists.ImportReplace
	ImportMerge        = lists.ImportMerge
	WatchingNone       = lists.WatchingNone
	WatchingAdded      = lists.WatchingAdded
	WatchingResumed    = lists.WatchingResumed
	WatchingRewatched  = lists.WatchingRewatched
	FavouriteAnime     = lists.FavouriteAnime
	FavouriteManga     = lists.FavouriteManga
	FavouriteCharacter = lists.FavouriteCharacter
	FavouriteStaff     = lists.FavouriteStaff
	FavouriteStudio    = lists.FavouriteStudio
	MaxFavourites      = lists.MaxFavourites
)

var (
	ErrInvalidEntry            = lists.ErrInvalidEntry
	ErrCustomListNotFound      = lists.ErrCustomListNotFound
	ErrInvalidListName         = lists.ErrInvalidListName
	ErrDuplicateListName       = lists.ErrDuplicateListName
	ErrInvalidFavouriteKind    = lists.ErrInvalidFavouriteKind
	ErrTooManyFavourites       = lists.ErrTooManyFavourites
	ErrMediaNotFound           = lists.ErrMediaNotFound
	ErrCustomSourceUnsupported = lists.ErrCustomSourceUnsupported
)
