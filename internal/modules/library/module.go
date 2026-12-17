// Package library is the per-profile library: the watch history and "continue watching"
// (continuity), the progress of an episode written to the profile's list, the lists themselves
// (entries, custom lists, favourites, the activity log, the list imports) and the playlists
// (see README.md: refactor steps S-17c and S-17d).
//
// This file wires the module (only internal/host imports it): New builds the use cases of
// application/ and the adapters of infrastructure/ from what host passes in Deps. Other code uses
// the module only through contracts/.
package library

import (
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/database/db"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	appcontinuity "seanime/internal/modules/library/application/continuity"
	"seanime/internal/modules/library/application/progress"
	library "seanime/internal/modules/library/contracts"
	continuity "seanime/internal/modules/library/contracts/continuity"
	lists "seanime/internal/modules/library/contracts/lists"
	"seanime/internal/modules/library/infrastructure/playlists"
	"seanime/internal/modules/library/infrastructure/router"
	"seanime/internal/modules/library/infrastructure/sqlite"
	"seanime/internal/profiles"
	"seanime/internal/profiles/metadata"
	"seanime/internal/util/filecache"

	"github.com/rs/zerolog"
)

// Deps is what the module needs from internal/host.
type Deps struct{}

// Module is the library module. It has no routes and no background work yet: the library
// endpoints are still legacy code (internal/handlers).
type Module struct {
	deps Deps
}

// New builds the module from its Deps.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

// NewProfileHistory builds the per-profile watch history store on profiles.db (watch_history and
// episode_progress). core.NewApp calls it (internal/host passes this function) when it builds the
// profiles runtime, which plugs it into continuity.
func NewProfileHistory(svc *profiles.Service) continuity.HistoryStore {
	return sqlite.NewHistoryStore(svc.DB())
}

// NewContinuity builds the watch history manager ("continue watching" and the resume position).
// Legacy code builds it through core.NewApp (internal/host passes this function), because the
// players that record the history are built there.
func NewContinuity(fileCacher *filecache.Cacher, logger *zerolog.Logger, database *db.Database) continuity.Manager {
	return appcontinuity.NewManager(&appcontinuity.NewManagerOptions{
		FileCacher: fileCacher,
		Logger:     logger,
		Database:   database,
	})
}

// NewProgress builds the Progress contract on the platform that platform returns on each call
// (the playback's platform: the profile that owns the playback). Its only user, the desktop
// playback manager, is parked (internal/parked/mediaplayers), so nothing wires it now.
func NewProgress(platform func() platform.Platform) library.Progress {
	return progress.New(platform)
}

// NewProfileLists builds the per-profile lists (list entries, custom lists, favourites, the
// activity log and the list imports, on profiles.db) behind the lists contract. core.NewApp calls
// it (internal/host passes this function) when it builds the profiles runtime: the lists are the
// platform installed behind the app's AniList platform. direct is the anonymous AniList client
// without the cache layer (public list imports) and transport sends a token import's requests.
func NewProfileLists(svc *profiles.Service, meta *metadata.Service, direct anilist.AnilistClient, transport *anilistapi.Transport, logger *zerolog.Logger) lists.Lists {
	return router.New(router.Options{
		Meta:             meta,
		DB:               svc.DB(),
		Logger:           logger,
		ActiveProfileIDs: svc.ActiveProfileIDs,
		Direct:           direct,
		Transport:        transport,
	})
}

// NewPlaylists builds the playlist queries on seanime.db (the playlists table). core.NewApp calls
// it (internal/host passes this function); the playlist handlers and the playlist manager use it.
func NewPlaylists(database *db.Database) anime.PlaylistStore {
	return playlists.NewStore(database)
}
