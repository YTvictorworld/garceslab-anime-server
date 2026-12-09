package domain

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
