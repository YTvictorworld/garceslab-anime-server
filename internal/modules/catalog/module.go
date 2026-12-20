// Package catalog is what the server knows about anime and manga as titles: AniList's data, the
// episode metadata, the custom sources and the AniList cache (see README.md: refactor step S-17b
// moves them here in phases).
//
// This file wires the module (only internal/host imports it): New builds the use cases of
// application/ from what host passes in Deps, and OpenCache picks the AniList cache that sits
// behind the AnilistClient port (infrastructure/catalogcache, two levels, cache first). Other
// modules use it only through contracts/.
package catalog

import (
	"context"
	"seanime/internal/modules/catalog/application"
	"seanime/internal/modules/catalog/contracts"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/modules/catalog/infrastructure/catalogcache"
	catalogsqlite "seanime/internal/modules/catalog/infrastructure/sqlite"
	"seanime/internal/modules/catalog/webapi"
	"seanime/internal/shared/logging"
	"seanime/internal/shared/sqlitex"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// Cache is the two-level, cache-first AniList cache of catalog data (L1 in memory, L2 in
// catalog-cache.db). It implements the anilist.CatalogCache port: core puts it in front of every
// AniList cache layer.
type Cache = catalogcache.Cache

// CacheStats is a snapshot of the cache's counters (Module.CacheStats).
type CacheStats = catalogcache.Stats

// OpenCache opens the catalog cache, with <dataDir>/catalog-cache.db as its second level.
// internal/host calls it from core.NewApp (ConfigOptions.CatalogCache), before the AniList
// platform is built, and then hands the cache to New in Deps.Cache.
func OpenCache(dataDir string, logger zerolog.Logger) (*Cache, error) {
	return catalogcache.Open(dataDir, logging.ForModule(logger, "catalog"))
}

// Deps is what the module needs from internal/host.
type Deps struct {
	// ActivePlatform returns the AniList platform in use now; it is called on every request
	// (the platform changes with the AniList login). Today it reads core.App's
	// AnilistPlatformRef.
	ActivePlatform func() platform.Platform
	// Cache is the catalog cache opened by OpenCache (nil: none could be opened). The module
	// runs its cleanup between Start and Stop and closes it on Stop.
	Cache *Cache
}

// Module is the catalog module (a host.Module).
type Module struct {
	catalog *application.Catalog
	cache   *Cache
}

// New builds the module from its Deps. Nothing runs until Start.
func New(deps Deps) *Module {
	return &Module{catalog: application.NewCatalog(deps.ActivePlatform), cache: deps.Cache}
}

// Name is the module's name in logs.
func (m *Module) Name() string { return "catalog" }

// Routes adds nothing: the catalog's routes (Web, refactor step S-19 (b)) are built by NewWeb and
// mounted by internal/host, on the mobile server too (which has no catalog module).
func (m *Module) Routes(*echo.Group) {}

// Web is the catalog's routes that moved from internal/handlers (refactor step S-19 (b)): the
// AniList collections, lists and details, MyAnimeList, the metadata, the custom sources' lists
// and the anime episode collection.
type (
	Web     = webapi.Handler
	WebDeps = webapi.Deps
	WebApp  = webapi.App
)

// NewWeb builds the catalog's routes from the legacy app (an adapter over core.App).
func NewWeb(deps WebDeps) *Web { return webapi.NewHandler(deps) }

// Start runs the catalog cache's cleanup in the background (expired rows, the size bound and a
// stats line in the log, every hour).
func (m *Module) Start(context.Context) error {
	if m.cache != nil {
		m.cache.Start()
	}
	return nil
}

// Stop stops the cleanup, cancels the cache's AniList requests in flight and closes
// catalog-cache.db, waiting at most until ctx ends (host's stop timeout). AniList reads made
// after it skip the cache's disk level.
func (m *Module) Stop(ctx context.Context) error {
	if m.cache != nil {
		return m.cache.CloseContext(ctx)
	}
	return nil
}

// CacheStats returns the catalog cache's counters (hits in memory and on disk, misses, joined
// requests, expired answers served, sizes). ok is false without a cache.
func (m *Module) CacheStats() (stats CacheStats, ok bool) {
	if m.cache == nil {
		return CacheStats{}, false
	}
	return m.cache.Stats(), true
}

// Catalog is what other modules may use (internal/host passes it to them).
func (m *Module) Catalog() contracts.Catalog { return m.catalog }

// ProfilesDBSchema is the module's versioned migrations in profiles.db: the metadata snapshots
// table (refactor step S-20). internal/host runs it after the profiles module's.
func ProfilesDBSchema() sqlitex.ModuleSchema {
	return catalogsqlite.Schema()
}
