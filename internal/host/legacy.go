package host

import (
	"context"
	"seanime/internal/core"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/modules/catalog"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/debrid"
	debridcontracts "seanime/internal/modules/debrid/contracts"
	"seanime/internal/modules/library"
	continuity "seanime/internal/modules/library/contracts/continuity"
	"seanime/internal/modules/releases"
	releasescontracts "seanime/internal/modules/releases/contracts"
	"seanime/internal/shared/eventbus"
	"seanime/internal/shared/settings"
	"seanime/internal/util/filecache"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// newSettingsStores creates the stores that cache the app settings (refactor step S-07) and the
// debrid settings (S-13) for the whole server: core.NewApp passes them to the app database. The legacy bridge
// db.CurrSettings reads it until it is removed (S-19). (The offline mode's store went with offline
// mode, parked in S-16a.)
func newSettingsStores() core.SettingsStores {
	stores := core.SettingsStores{
		App: settings.NewStore[models.Settings](),
		// The debrid settings and the dummy debrid settings (refactor step S-13).
		Debrid:      settings.NewStore[models.DebridSettings](),
		DummyDebrid: settings.NewStore[models.DummyDebridSettings](),
	}
	db.UseSettingsStoreForCurrSettings(stores.App)
	return stores
}

// legacyDeps builds the modules' dependencies from core.App, the bridge while the legacy code
// owns the logger, the configuration and the databases. It shrinks as core.App empties out and
// goes away with it (refactor step S-19).
func legacyDeps(app *core.App, bus *eventbus.Bus) Deps {
	return Deps{
		Logger:    *app.Logger,
		Bus:       bus,
		DataDir:   app.Config.Data.AppDataDir,
		IsOffline: app.IsOffline,
		// Read on every call: the active platform changes with the AniList login.
		ActivePlatform: app.AnilistPlatformRef.Get,
		CatalogCache:   catalogCacheOf(app),
		TVPlayback:     app.TVUpdatesPlayback(),
	}
}

// openCatalogCache opens the catalog module's cache for core.NewApp (ConfigOptions.CatalogCache).
// If catalog-cache.db can't be opened the server still starts, without it (network first).
func openCatalogCache(dataDir string) anilist.CatalogCache {
	cache, err := catalog.OpenCache(dataDir, log.Logger)
	if err != nil {
		log.Warn().Err(err).Msg("host: Could not open the catalog cache; AniList is asked first, as before")
		return nil // not a nil *catalog.Cache in the interface
	}
	return cache
}

// catalogCacheOf returns the catalog cache core.NewApp opened (nil: none).
func catalogCacheOf(app *core.App) *catalog.Cache {
	cache, _ := app.CatalogCache.(*catalog.Cache)
	return cache
}

// newContinuity builds the library module's watch history manager (refactor step S-17c).
// core.NewApp calls it with its file cache, logger and database when it builds the players that
// record the watch history, which are still legacy code.
func newContinuity(fileCacher *filecache.Cacher, logger *zerolog.Logger, database *db.Database) continuity.Manager {
	return library.NewContinuity(fileCacher, logger, database)
}

// newReleases builds the releases module's services (refactor step S-14). core.NewApp calls it
// with its torrent search, metadata provider and an AniList platform (the playback one for the
// debrid client and torrent streaming, the app's one for the availability search), which are
// still legacy code.
func newReleases(deps core.ReleasesDeps) releasescontracts.Releases {
	return releases.New(releases.Deps{
		Logger:              deps.Logger,
		TorrentRepository:   deps.TorrentRepository,
		MetadataProviderRef: deps.MetadataProviderRef,
		PlatformRef:         deps.PlatformRef,
	})
}

// newEpisodeAvailability builds the releases module's episode availability monitor (S-14);
// core.NewApp gives it the search and the provider and stops it on shutdown.
func newEpisodeAvailability(
	search func(ctx context.Context, providerID string, media *anilist.BaseAnime, episodeNumber int) (bool, error),
	providerID func() (string, bool),
	onUpdated func(),
) core.EpisodeAvailability {
	return releases.NewEpisodeAvailability(search, providerID, onUpdated)
}

// newDebridProviders builds the debrid module's provider factory (refactor step S-13). core.NewApp
// calls it with its logger, database and the dummy provider's feature flag when it builds the
// debrid client, which is still legacy code; the bridge goes away when the client moves to the
// playback module (S-15) and gets the factory from host directly.
func newDebridProviders(logger *zerolog.Logger, database *db.Database, dummyEnabled bool) debridcontracts.ProviderFactory {
	return debrid.New(debrid.Deps{Logger: logger, Database: database, DummyEnabled: dummyEnabled}).Providers()
}
