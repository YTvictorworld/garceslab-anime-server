package host

import (
	"embed"
	"seanime/internal/core"
	"seanime/internal/cron"
	"seanime/internal/database/db"
	"seanime/internal/host/seanimedb"
	"seanime/internal/modules/debrid"
	"seanime/internal/modules/library"
	"seanime/internal/shared/sqlitex"
	"seanime/internal/updater"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

func startApp(embeddedLogo []byte) (*core.App, core.SeanimeFlags, *updater.SelfUpdater) {
	// Print the header
	core.PrintHeader()

	// Get the flags
	flags := core.GetSeanimeFlags()

	selfupdater := updater.NewSelfUpdater()

	// Create the app instance
	app := core.NewApp(appConfigOptions(flags, embeddedLogo), selfupdater)

	app.InitLogging(flags.Update)

	return app, flags, selfupdater
}

// appConfigOptions are core's options for the normal server: the modules core.NewApp builds
// through internal/host. Tests build the app with them to go through the real wiring.
func appConfigOptions(flags core.SeanimeFlags, embeddedLogo []byte) *core.ConfigOptions {
	return &core.ConfigOptions{
		Flags:        flags,
		EmbeddedLogo: embeddedLogo,
		Settings:     newSettingsStores(),
		// Offline mode is parked; the profile importer still reads its "no account" collection.
		ServerLocalAccountCollection: serverLocalAccountCollection,
		// The catalog's two-level AniList cache (catalog-cache.db), in front of every AniList
		// cache layer; the catalog module gets it back through core.App (legacy.go).
		CatalogCache: openCatalogCache,
		// seanime.db, with the tables of the debrid module (its own table, refactor step S-13) and
		// of the parked features, with their owners' versioned migrations (S-20, S-19 (c)).
		OpenDatabase: openSeanimeDB(databaseModels()),
		// The debrid client builds its providers with the debrid module (S-13).
		DebridProviders: newDebridProviders,
		// profiles.db and the profiles module (S-12).
		OpenProfiles: openProfiles,
		// The watch history manager is the library module's (S-17c).
		NewContinuity:     newContinuity,
		NewProfileHistory: library.NewProfileHistory,
		// The per-profile lists and the playlists are the library module's (S-17d).
		NewProfileLists: library.NewProfileLists,
		NewPlaylists:    library.NewPlaylists,
		// Auto-select, the torrent analysis, the track probe and the episode availability are
		// the releases module's (S-14).
		NewReleases:            newReleases,
		NewEpisodeAvailability: newEpisodeAvailability,
		// The debrid stream start is the playback module's (S-15).
		NewPlayback: newPlayback,
		// The extension repository is the extensions module's (S-18b).
		NewExtensions: newExtensions,
	}
}

func startAppLoop(webFS *embed.FS, app *core.App, flags core.SeanimeFlags, selfupdater *updater.SelfUpdater) {
	updateMode := flags.Update

appLoop:
	for {
		switch updateMode {
		case true:

			log.Log().Msg("Running in update mode")

			// Print the header
			core.PrintHeader()

			// Run the self-updater
			err := selfupdater.Run()
			if err != nil {
			}

			log.Log().Msg("Shutting down in 10 seconds...")
			time.Sleep(10 * time.Second)

			break appLoop
		case false:

			// Create the echo app instance
			echoApp := core.NewEchoApp(app, webFS)

			// Garceslab Anime (refactor S-06): the modules of internal/modules (modules.go)
			mods := newModuleSet(app)

			// Initialize the routes: every module's, under the same /api/v1 group
			initRoutes(app, echoApp, mods.routeSetup())

			// Start the modules before the server answers
			mods.startOrExit()

			// Run the server
			core.RunEchoServer(app, echoApp)

			// Run the jobs in the background
			cron.RunJobs(cronApp{app: app})

			select {
			case <-selfupdater.Started():
				mods.stop()
				app.Cleanup()
				updateMode = true
				break
			}
		}
		continue
	}
}

// databaseModels are the models of seanime.db's tables that internal/database can't import, by
// owner: the debrid module's own table first, then the parked features' (the order the server
// migrated them in before refactor step S-20).
func databaseModels() []sqlitex.OwnedModels {
	return append([]sqlitex.OwnedModels{{Owner: "debrid", Models: debrid.Models()}}, parkedDatabaseModels()...)
}

// openSeanimeDB is core's OpenDatabase: seanime.db with the owners' tables and extra
// (internal/host/seanimedb).
func openSeanimeDB(extra []sqlitex.OwnedModels) func(dataDir, name string, logger *zerolog.Logger, stores db.Options) (*db.Database, error) {
	return func(dataDir, name string, logger *zerolog.Logger, stores db.Options) (*db.Database, error) {
		return seanimedb.Open(dataDir, name, logger, seanimedb.Options{Database: stores, Extra: extra})
	}
}
