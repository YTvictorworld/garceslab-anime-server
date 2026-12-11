package application

import (
	"context"
	"seanime/internal/modules/episodetags/domain"
)

// The ports: what the use cases need from outside. module.go plugs in the adapters of
// infrastructure/ (jikan, filecache); internal/host passes the Catalog.

// Fetcher gets every episode of a MyAnimeList anime from the tags providers
// (infrastructure/jikan). A 404 is an answer: an Entry with NotFound set.
type Fetcher interface {
	FetchAll(ctx context.Context, malID int) (*domain.Entry, error)
}

// Cache keeps the fetched tags between restarts (infrastructure/filecache).
type Cache interface {
	// Load returns the cached entry of malID; nil without an error when there is none or it
	// can't be used (a corrupt file is fetched again and overwritten). The error is for a file
	// that exists but can't be read.
	Load(malID int) (*domain.Entry, error)
	// Save stores an entry, replacing the previous one of the same anime.
	Save(entry *domain.Entry) error
}

// Catalog tells what the tags need to know about an AniList anime. It is the catalog's job;
// until the catalog module exists, internal/host answers from the AniList platform.
type Catalog interface {
	// MalID returns the anime's MyAnimeList id (0 when it has none or isn't found) and its
	// AniList status ("RELEASING", "FINISHED", ...; "" when unknown).
	MalID(ctx context.Context, mediaID int) (malID int, status string, err error)
}
