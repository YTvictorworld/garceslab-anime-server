package lists

// The types the list endpoints answer with and take, and the errors of the lists (moved from
// internal/profiles/localplatform in refactor step S-17d; their TypeScript names have no prefix,
// as before).

import (
	"errors"
	"seanime/internal/modules/catalog/contracts/anilist"
)

// MaxNotesLength caps the notes of an entry (in characters).
const MaxNotesLength = 5000

// ErrInvalidEntry is a malformed entry edit.
var ErrInvalidEntry = errors.New("invalid list entry")

// ProfileEntryEdit is a partial edit of a list entry. Nil fields are unchanged.
// A date with every part null clears it; empty notes clear them.
type ProfileEntryEdit struct {
	Status                *string           `json:"status,omitempty"`
	ScoreRaw              *int              `json:"scoreRaw,omitempty"` // 0-100, 0 clears it
	Progress              *int              `json:"progress,omitempty"`
	Repeat                *int              `json:"repeat,omitempty"`
	Private               *bool             `json:"private,omitempty"`
	HiddenFromStatusLists *bool             `json:"hiddenFromStatusLists,omitempty"`
	Notes                 *string           `json:"notes,omitempty"`
	StartedAt             *ProfileFuzzyDate `json:"startedAt,omitempty"`
	CompletedAt           *ProfileFuzzyDate `json:"completedAt,omitempty"`
	// CustomListIDs replaces the entry's custom list membership when set.
	CustomListIDs *[]int64 `json:"customListIds,omitempty"`
}

// ProfileEntryDetails is one entry with every editable field.
type ProfileEntryDetails struct {
	ID                    int64            `json:"id"`
	MediaID               int              `json:"mediaId"`
	Status                string           `json:"status"`
	Progress              int              `json:"progress"`
	ScoreRaw              *int             `json:"scoreRaw,omitempty"`
	Repeat                int              `json:"repeat"`
	Private               bool             `json:"private"`
	HiddenFromStatusLists bool             `json:"hiddenFromStatusLists"`
	Notes                 *string          `json:"notes,omitempty"`
	StartedAt             ProfileFuzzyDate `json:"startedAt"`
	CompletedAt           ProfileFuzzyDate `json:"completedAt"`
	CustomListIDs         []int64          `json:"customListIds"`
	IsFavourite           bool             `json:"isFavourite"`
	CreatedAt             int64            `json:"createdAt"`
	UpdatedAt             int64            `json:"updatedAt"`
}

// ProfileRecentlyWatched is a media the profile watched recently (its latest
// watch history position) with its list entry, if any.
type ProfileRecentlyWatched struct {
	MediaID       int                `json:"mediaId"`
	EpisodeNumber int                `json:"episodeNumber"`
	PositionSec   float64            `json:"positionSec"`
	Duration      float64            `json:"duration"`
	UpdatedAt     int64              `json:"updatedAt"`
	ListStatus    *string            `json:"listStatus,omitempty"`
	ListProgress  *int               `json:"listProgress,omitempty"`
	Media         *anilist.BaseAnime `json:"media,omitempty"`
}

var (
	ErrCustomListNotFound = errors.New("custom list not found")
	ErrInvalidListName    = errors.New("invalid custom list name")
)

// ProfileCustomList is a custom list with the media ids it holds.
type ProfileCustomList struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Position int    `json:"position"`
	MediaIDs []int  `json:"mediaIds"`
}

// ErrDuplicateListName: another custom list of the profile has that name.
var ErrDuplicateListName = errors.New("a custom list with that name already exists")

// ImportMode is the conflict policy of an import (plan §3.5).
type ImportMode string

const (
	// ImportReplace deletes the profile's anime list and custom lists first.
	ImportReplace ImportMode = "replace"
	// ImportMerge keeps, for each media, the most recently updated entry.
	ImportMerge ImportMode = "merge"
)

// ProfileImportEntry is one list entry to import (AniList list, JSON export...).
type ProfileImportEntry struct {
	MediaID               int                `json:"mediaId"`
	Status                string             `json:"status"`
	Progress              int                `json:"progress"`
	ScoreRaw              *int               `json:"scoreRaw,omitempty"`
	Repeat                int                `json:"repeat"`
	Private               bool               `json:"private"`
	HiddenFromStatusLists bool               `json:"hiddenFromStatusLists,omitempty"`
	Notes                 *string            `json:"notes,omitempty"`
	StartedAt             ProfileFuzzyDate   `json:"startedAt"`
	CompletedAt           ProfileFuzzyDate   `json:"completedAt"`
	CreatedAt             int64              `json:"createdAt,omitempty"`
	UpdatedAt             int64              `json:"updatedAt,omitempty"`
	CustomLists           []string           `json:"customLists,omitempty"`
	Media                 *anilist.BaseAnime `json:"-"`
}

// ProfileImportResult summarizes an import.
type ProfileImportResult struct {
	Imported int      `json:"imported"`
	Updated  int      `json:"updated"`
	Skipped  int      `json:"skipped"`
	Errors   []string `json:"errors,omitempty"`
	// Favourites is how many favourites were added (phase 3).
	Favourites int `json:"favourites,omitempty"`
}

// WatchingAction is what MarkWatchingOnStart did.
type WatchingAction string

const (
	WatchingNone      WatchingAction = "none"
	WatchingAdded     WatchingAction = "added"     // not in the list -> CURRENT
	WatchingResumed   WatchingAction = "resumed"   // PLANNING/PAUSED/DROPPED -> CURRENT
	WatchingRewatched WatchingAction = "rewatched" // COMPLETED -> REPEATING (or CURRENT)
)

// MarkWatchingOptions configures MarkWatchingOnStart (profile settings).
type MarkWatchingOptions struct {
	// CompletedAction is the status for an anime that was COMPLETED: REPEATING
	// (default) or CURRENT.
	CompletedAction anilist.MediaListStatus
}

const (
	FavouriteAnime     = "ANIME"
	FavouriteManga     = "MANGA"
	FavouriteCharacter = "CHARACTER"
	FavouriteStaff     = "STAFF"
	FavouriteStudio    = "STUDIO"
	// MaxFavourites caps the favourites of one kind (AniList has no hard limit, but
	// an import must not grow without bounds).
	MaxFavourites = 5000
)

var (
	ErrInvalidFavouriteKind = errors.New("invalid favourite kind")
	ErrTooManyFavourites    = errors.New("too many favourites")
)

// ProfileFavourite is one of the profile's favourites. Media is set for anime
// favourites when the metadata is available.
type ProfileFavourite struct {
	Kind      string             `json:"kind"`
	RefID     int                `json:"refId"`
	Position  int                `json:"position"`
	CreatedAt int64              `json:"createdAt"`
	Media     *anilist.BaseAnime `json:"media,omitempty"`
}

var (
	// ErrMediaNotFound means the media is not in the profile's list.
	ErrMediaNotFound = errors.New("media not found")
	// ErrCustomSourceUnsupported: extension (custom source) media can't be saved in
	// a profile list yet (their lists are global upstream).
	ErrCustomSourceUnsupported = errors.New("custom source entries are not supported in profile lists yet")
)

// ProfileFuzzyDate is AniList's partial date (any part may be missing).
type ProfileFuzzyDate struct {
	Year  *int `json:"year"`
	Month *int `json:"month"`
	Day   *int `json:"day"`
}

// IsZero reports whether no part of the date is set.
func (d ProfileFuzzyDate) IsZero() bool { return d.Year == nil && d.Month == nil && d.Day == nil }
