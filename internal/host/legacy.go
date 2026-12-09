package host

import (
	"context"
	"seanime/internal/core"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/local"
	"seanime/internal/platforms/platform"
	"seanime/internal/shared/eventbus"
	"seanime/internal/shared/settings"
	"seanime/internal/util"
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
		Logger:    *app.Logger,
		Bus:       bus,
		DataDir:   app.Config.Data.AppDataDir,
		IsOffline: app.IsOffline,
		Catalog:   legacyCatalog{platform: app.AnilistPlatformRef},
	}
}

// legacyCatalog answers Catalog from the AniList platform of core.App, until the catalog
// module owns the anime metadata (S-17).
type legacyCatalog struct {
	// platform is read on every call: the active platform changes with the AniList login and
	// the offline mode.
	platform *util.Ref[platform.Platform]
}

// MalID asks the platform for the anime (cached by the platform). A missing anime or MAL id
// gives 0; a missing status gives "".
func (c legacyCatalog) MalID(ctx context.Context, mediaID int) (int, string, error) {
	media, err := c.platform.Get().GetAnime(ctx, mediaID)
	if err != nil {
		return 0, "", err
	}
	if media == nil {
		return 0, "", nil
	}
	malID, status := 0, ""
	if media.IDMal != nil {
		malID = *media.IDMal
	}
	if media.Status != nil {
		status = string(*media.Status)
	}
	return malID, status, nil
}
