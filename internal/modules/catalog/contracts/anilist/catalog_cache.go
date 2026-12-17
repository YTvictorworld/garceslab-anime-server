package anilist

// CatalogCache puts the catalog module's cache in front of an AniList client (PLAN §8.8, "two
// level catalog cache"). The catalog module implements it; the legacy cache layer
// (internal/catalog/anilistcache) asks it for the client it hands out, so every AniList platform
// and the profiles runtime read the catalog cache first.
type CatalogCache interface {
	// Wrap returns the client to use instead of upstream.PerUser. Catalog reads (an anime or a
	// manga, its details, studios, searches, lists, airing schedules) are answered from the
	// cache first; everything else (the user's collections, viewer, stats, list changes and
	// their queue, raw queries) goes to upstream.PerUser unchanged. The returned client also has
	// an `Unwrap() AnilistClient` method that returns upstream.PerUser.
	Wrap(upstream CatalogUpstream) AnilistClient
}

// CatalogUpstream is what a CatalogCache gets from the cache layer it sits in front of.
type CatalogUpstream struct {
	// PerUser is the network-first cache layer: per-user data and list changes go there.
	PerUser AnilistClient
	// Client returns the AniList client in use now (it changes with the AniList login); the
	// catalog cache asks it on a miss.
	Client func() AnilistClient
	// Report tells the process-wide AniList health state how a request went (nil: it worked),
	// as the cache layer's own requests do: enough failures mark AniList down.
	Report func(err error)
	// IsWorking reports whether AniList is marked working. While it is down, an expired answer
	// is served at once and refreshed in the background.
	IsWorking func() bool
	// Enabled reports whether caching is on (the "disable the AniList cache layer" setting);
	// when it is off, every read goes straight to Client.
	Enabled func() bool
}
