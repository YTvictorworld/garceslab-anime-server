// Package domain holds the rules of episode tags: what an episode is (canon, filler, recap or
// mixed) and the cached data of one anime. No network or disk here.
//
// Episode numbers are MyAnimeList's. They are mapped 1:1 to the episode list's
// episodeNumber (AniList numbering), which matches for almost every anime because
// AniList and MAL usually split seasons the same way. When they don't (a split
// cour that one site lists as two entries and the other as one, or an AniList
// entry numbered from where the previous season ended), the tags of that entry
// are shifted or missing. This package doesn't try to repair that.
package domain

import "time"

// Kind is what an episode is.
type Kind string

const (
	KindCanon  Kind = "canon"
	KindFiller Kind = "filler"
	KindRecap  Kind = "recap"
	// KindMixed is a partly canon, partly filler episode. No current source
	// reports it; the type and the clients' rendering are ready for one.
	KindMixed Kind = "mixed"
)

// KindOf classifies a source episode. A recap that is also flagged filler is
// shown as a recap.
func KindOf(filler, recap bool) Kind {
	switch {
	case recap:
		return KindRecap
	case filler:
		return KindFiller
	default:
		return KindCanon
	}
}

// Entry is the cached data for one MAL anime.
type Entry struct {
	MalID     int       `json:"malId"`
	FetchedAt time.Time `json:"fetchedAt"`
	Source    string    `json:"source,omitempty"`
	// NotFound is true when the providers answered 404 (the anime isn't on MAL).
	NotFound bool `json:"notFound,omitempty"`
	// Episodes maps the MAL episode number to its kind.
	Episodes map[int]Kind `json:"episodes"`
}

// The AniList statuses that matter here (the catalog passes AniList's status as it is).
const (
	StatusReleasing      = "RELEASING"
	StatusNotYetReleased = "NOT_YET_RELEASED"
)

// Airing reports whether an anime with this AniList status is still airing, which picks how
// often its tags are refreshed (daily while airing, monthly once finished). An unknown status
// ("") counts as airing: the shorter refresh interval.
func Airing(status string) bool {
	return status == "" || status == StatusReleasing || status == StatusNotYetReleased
}
