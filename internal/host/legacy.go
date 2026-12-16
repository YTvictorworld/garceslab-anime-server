package host

import (
	"seanime/internal/core"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/shared/eventbus"
	"seanime/internal/shared/settings"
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
	}
}
