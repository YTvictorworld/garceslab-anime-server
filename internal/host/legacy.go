package host

import (
	"seanime/internal/core"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/modules/catalog"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/shared/eventbus"
	"seanime/internal/shared/settings"

	"github.com/rs/zerolog/log"
)

// newSettingsStores creates the store that caches the app settings for the whole server
// (refactor step S-07): core.NewApp passes it to the app database. The legacy bridge
// db.CurrSettings reads it until it is removed (S-19). (The offline mode's store went with offline
// mode, parked in S-16a.)
func newSettingsStores() core.SettingsStores {
	stores := core.SettingsStores{
		App: settings.NewStore[models.Settings](),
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
