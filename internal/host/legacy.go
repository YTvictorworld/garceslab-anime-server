package host

import (
	"seanime/internal/core"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/modules/debrid"
	debridcontracts "seanime/internal/modules/debrid/contracts"
	"seanime/internal/shared/eventbus"
	"seanime/internal/shared/settings"

	"github.com/rs/zerolog"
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
	}
}

// newDebridProviders builds the debrid module's provider factory (refactor step S-13). core.NewApp
// calls it with its logger, database and the dummy provider's feature flag when it builds the
// debrid client, which is still legacy code; the bridge goes away when the client moves to the
// playback module (S-15) and gets the factory from host directly.
func newDebridProviders(logger *zerolog.Logger, database *db.Database, dummyEnabled bool) debridcontracts.ProviderFactory {
	return debrid.New(debrid.Deps{Logger: logger, Database: database, DummyEnabled: dummyEnabled}).Providers()
}
