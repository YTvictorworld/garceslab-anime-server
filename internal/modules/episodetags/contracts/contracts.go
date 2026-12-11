// Package contracts is what the API and other modules may use from the episode tags module:
// the Service and the answer it gives.
package contracts

import (
	"context"
	"seanime/internal/modules/episodetags/domain"
)

// Service answers the episode tags of an anime.
type Service interface {
	// ForMedia returns the tags of an AniList anime. It never waits for the tags providers:
	// see Status for what the answer can be. Only the catalog lookup of the anime's MyAnimeList
	// id may wait (it is cached).
	ForMedia(ctx context.Context, mediaID int) Response
}

// Status says whether a Response has data.
type Status string

const (
	// StatusReady: Episodes holds the tags (possibly stale while a refresh runs).
	StatusReady Status = "ready"
	// StatusPending: nothing cached yet; a background fetch is queued or running.
	StatusPending Status = "pending"
	// StatusUnavailable: no data for this anime (no MAL id, not on MAL, every
	// provider failed recently, the feature is disabled or the server is offline).
	StatusUnavailable Status = "unavailable"
)

// Response is what GET /api/v1/anime/episode-tags/{id} returns.
type Response struct {
	Status Status `json:"status"`
	// MalID is the MyAnimeList id the tags come from (0 when unknown).
	MalID int `json:"malId"`
	// Episodes maps an episode number (as a string, MAL numbering = the
	// episode list's episodeNumber) to its kind. Empty unless Status is "ready".
	Episodes map[string]domain.Kind `json:"episodes"`
	// HasNonCanon is true when at least one episode is filler, recap or mixed.
	// Clients show tags only then, so an all-canon anime shows nothing.
	HasNonCanon bool `json:"hasNonCanon"`
	// FetchedAt is when the tags were fetched (RFC 3339), empty without data.
	FetchedAt string `json:"fetchedAt,omitempty"`
	// Source is the provider that served the data ("tenrai", "jikan-edge", "jikan").
	Source string `json:"source,omitempty"`
}
