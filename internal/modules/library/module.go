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
	"context"
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/database/db"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/modules/extensions/contracts/hook"
	appcontinuity "seanime/internal/modules/library/application/continuity"
	"seanime/internal/modules/library/application/progress"
	library "seanime/internal/modules/library/contracts"
	continuity "seanime/internal/modules/library/contracts/continuity"
	lists "seanime/internal/modules/library/contracts/lists"
	"seanime/internal/modules/library/infrastructure/playlists"
	"seanime/internal/modules/library/infrastructure/router"
	"seanime/internal/modules/library/infrastructure/sqlite"
	"seanime/internal/modules/library/webapi"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/profiles/metadata"
	"seanime/internal/shared/eventbus"
	"seanime/internal/shared/sqlitex"
	"seanime/internal/util/filecache"

	"github.com/labstack/echo/v4"

	"github.com/rs/zerolog"
)

// Deps is what the module needs from internal/host.
type Deps struct {
	// Lists returns the per-profile lists core.NewApp built with NewProfileLists (nil: the server
	// has no profiles runtime; the list routes answer 503).
	Lists func() lists.Lists
	// RefreshCollection refreshes the anime collection of the profile in ctx after a list change
	// (legacy core.App until the collection moves, S-15/S-19).
	RefreshCollection func(ctx context.Context)
}

// Module is the library module. Its routes are the current profile's lists (refactor step S-12);
// the rest of the library routes are its Web (NewWeb, refactor step S-19 (b)), which host mounts
// on both servers.
type Module struct {
	deps    Deps
	handler *webapi.Handler
}

// New builds the module from its Deps.
func New(deps Deps) *Module {
	return &Module{deps: deps, handler: webapi.NewHandler(deps.Lists, deps.RefreshCollection)}
}

// Name is the module's folder name.
func (m *Module) Name() string { return "library" }

// Routes adds the current profile's list routes (/api/v1/profiles/me/lists, favourites, entries,
// recently-watched, activity).
func (m *Module) Routes(v1 *echo.Group) { m.handler.Routes(v1) }

// Web is the library's routes that moved from internal/handlers (refactor step S-19 (b)): the
// library collection, the anime entries, the local files, the folder picker, the file caches and
// the watch history. internal/host builds them with NewWeb and mounts them on the normal server
// and on the mobile server, which has no library module.
type (
	Web         = webapi.WebHandler
	WebDeps     = webapi.WebDeps
	WebApp      = webapi.WebApp
	WebSecurity = webapi.WebSecurity
)

// NewWeb builds the library's routes from the legacy app (an adapter over core.App) and the
// security module's checks.
func NewWeb(deps WebDeps) *Web { return webapi.NewWebHandler(deps) }

// OpenDirInExplorer opens a folder in the file manager of the server's machine (the tray menu
// of the Windows server uses it too).
func OpenDirInExplorer(dir string) { webapi.OpenDirInExplorer(dir) }

// Start does nothing: the module has no background work of its own yet.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }

// NewProfileHistory builds the per-profile watch history store on profiles.db (watch_history and
// episode_progress), opened by internal/host. core.NewApp calls it (internal/host passes this
// function) when it builds the profiles runtime, which plugs it into continuity.
func NewProfileHistory(db *sqlitex.DB) continuity.HistoryStore {
	return sqlite.NewHistoryStore(db.Gorm())
}

// NewContinuity builds the watch history manager ("continue watching" and the resume position).
// Legacy code builds it through core.NewApp (internal/host passes this function), because the
// players that record the history are built there.
// hooks is the server's hook manager (refactor step S-18b (d)).
func NewContinuity(fileCacher *filecache.Cacher, logger *zerolog.Logger, database *db.Database, hooks hook.Manager, bus *eventbus.Bus) continuity.Manager {
	return appcontinuity.NewManager(&appcontinuity.NewManagerOptions{
		FileCacher:  fileCacher,
		Logger:      logger,
		Database:    database,
		HookManager: hooks,
		Bus:         bus, // Garceslab Anime: the episode progress events
	})
}

// NewProgress builds the Progress contract on the platform that platform returns on each call
// (the playback's platform: the profile that owns the playback). Its only user, the desktop
// playback manager, is parked (internal/parked/mediaplayers), so nothing wires it now.
func NewProgress(platform func() platform.Platform) library.Progress {
	return progress.New(platform)
}

// NewProfileLists builds the per-profile lists (list entries, custom lists, favourites, the
// activity log and the list imports, on profiles.db, opened by internal/host) behind the lists
// contract. core.NewApp calls it (internal/host passes this function) when it builds the profiles
// runtime: the lists are the platform installed behind the app's AniList platform. svc gives the
// active profiles, direct is the anonymous AniList client without the cache layer (public list
// imports), transport sends a token import's requests and hooks is the server's hook manager
// (refactor step S-18b (d)).
func NewProfileLists(db *sqlitex.DB, svc profiles.Service, meta *metadata.Service, direct anilist.AnilistClient, transport *anilistapi.Transport, logger *zerolog.Logger, hooks hook.Manager) lists.Lists {
	return router.New(router.Options{
		HookManager:      hooks,
		Meta:             meta,
		DB:               db.Gorm(),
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

// ProfilesDBSchema is the module's versioned migrations in profiles.db (refactor step S-20).
// internal/host runs it after the profiles module's.
func ProfilesDBSchema() sqlitex.ModuleSchema {
	return sqlite.Schema()
}
