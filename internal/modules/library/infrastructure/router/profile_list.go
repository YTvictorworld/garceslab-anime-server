package router

// The lists contract on top of the local platforms (refactor step S-17d): For gives a profile's
// list, which adds the imports of the importer to the platform's own methods.

import (
	"context"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/modules/library/contracts/history"
	lists "seanime/internal/modules/library/contracts/lists"
	"seanime/internal/modules/library/infrastructure/importer"
	"seanime/internal/modules/library/infrastructure/localplatform"
)

// profileList is one profile's list: its local platform plus the imports.
type profileList struct {
	*localplatform.Platform
	r *Router
}

var _ lists.ProfileList = (*profileList)(nil)

// anilistSources are the AniList readers of an import: the anonymous client for public lists
// and favourites, a token client for a private list (the token is used for this import only).
func (r *Router) anilistSources() lists.AnilistSources {
	return lists.AnilistSources{
		Public:           importer.ClientFetcher{Client: r.direct},
		PublicFavourites: importer.PublicFavourites{Query: importer.ClientQuery(r.direct), Logger: r.logger},
		NewAccount: func(token string) (lists.AccountFetcher, error) {
			c, err := importer.NewTokenClient(r.transport, token, r.logger)
			if err != nil {
				return nil, err
			}
			return c, nil
		},
	}
}

func (l *profileList) ImportAnilist(ctx context.Context, opts lists.AnilistImportOptions) (*lists.ProfileImportResult, error) {
	src := l.r.anilistSources()
	if opts.Sources != nil {
		src = *opts.Sources
	}
	return importer.ImportAnilist(ctx, l.Platform, src, opts)
}

func (l *profileList) ImportCollection(ctx context.Context, col *anilist.AnimeCollection, mode lists.ImportMode, source string) (*lists.ProfileImportResult, error) {
	return importer.ImportCollection(ctx, l.Platform, col, mode, source)
}

func (l *profileList) ImportHistory(ctx context.Context, watchHistory []history.WatchHistoryRow, episodeProgress []history.EpisodeProgressRow, mode lists.ImportMode) error {
	return importer.ImportContinuity(ctx, l.r.db, l.ProfileID(), watchHistory, episodeProgress, mode)
}

// LanePlatform is the router for the server-side playback (see LanePlatform in lane_platform.go).
func (r *Router) LanePlatform(withCtx func(ctx context.Context) context.Context) platform.Platform {
	return NewLanePlatform(r, withCtx)
}

// PublicAnimeCollection reads the public anime list of an AniList user with the anonymous client.
func (r *Router) PublicAnimeCollection(ctx context.Context, userName string) (*anilist.AnimeCollection, error) {
	return importer.ClientFetcher{Client: r.direct}.AnimeCollection(ctx, &userName)
}
