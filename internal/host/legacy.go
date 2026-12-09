package host

import (
	"seanime/internal/core"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/local"
	"seanime/internal/shared/eventbus"
	"seanime/internal/shared/settings"
)

// newSettingsStores creates the stores that cache the settings for the whole server (refactor
// step S-07): core.NewApp passes them to the app database and to the offline-mode database. The
// legacy bridges db.CurrSettings and local.CurrSettings read them until they are removed (S-19).
func newSettingsStores() core.SettingsStores {
	stores := core.SettingsStores{
		App:     settings.NewStore[models.Settings](),
		Offline: settings.NewStore[local.Settings](),
	}
	db.UseSettingsStoreForCurrSettings(stores.App)
	local.UseSettingsStoreForCurrSettings(stores.Offline)
	return stores
}

// legacyDeps builds the modules' dependencies from core.App, the bridge while the legacy code
// owns the logger, the configuration and the databases. It shrinks as core.App empties out and
// goes away with it (refactor step S-19).
func legacyDeps(app *core.App, bus *eventbus.Bus) Deps {
	return Deps{
		Logger: *app.Logger,
		Bus:    bus,
	}
}
