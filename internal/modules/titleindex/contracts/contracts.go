// Package contracts is what the title index module offers the API: the suggestions of
// GET /api/v1/search/suggest (TypeScript prefix TitleIndex_, as before) and the Service the
// handler asks (refactor step S-09).
package contracts

// Suggestion is one anime suggested for a partial title.
type Suggestion struct {
	// MediaID is the AniList anime id.
	MediaID int `json:"mediaId"`
	// Title is the database's main title (usually the romaji title).
	Title string `json:"title"`
	// Matched is the synonym that matched the query, when it wasn't the main title.
	Matched string `json:"matched,omitempty"`
	// Year is the year the anime started (0 when unknown).
	Year int `json:"year,omitempty"`
	// Format is TV, MOVIE, OVA, ONA or SPECIAL (a subset of AniList's MediaFormat; empty when unknown).
	Format   string `json:"format,omitempty"`
	Episodes int    `json:"episodes,omitempty"`
	// Picture and Thumbnail are cover image URLs from the database, when it has them.
	Picture   string `json:"picture,omitempty"`
	Thumbnail string `json:"thumbnail,omitempty"`
}

// Service searches the local title index.
type Service interface {
	// Search returns the anime whose titles match query, best first, at most limit (an empty
	// list while there is no index).
	Search(query string, limit int) []Suggestion
}
