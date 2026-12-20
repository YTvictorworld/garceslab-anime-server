package host

import (
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/parked/autodownloader"
	autodownloadermodels "seanime/internal/parked/autodownloader/models"
	"seanime/internal/parked/discord"
	"seanime/internal/parked/extensionplayground"
	"seanime/internal/parked/libraryexplorer"
	"seanime/internal/parked/manga"
	mangamodels "seanime/internal/parked/manga/models"
	"seanime/internal/parked/mediaplayers"
	"seanime/internal/parked/mpvcore"
	"seanime/internal/parked/nakama"
	"seanime/internal/parked/offline"
	offlinemodels "seanime/internal/parked/offline/models"
	"seanime/internal/parked/onlinestream"
	onlinestreammodels "seanime/internal/parked/onlinestream/models"
	"seanime/internal/parked/report"
	"seanime/internal/parked/scanner"
	scannermodels "seanime/internal/parked/scanner/models"
	"seanime/internal/parked/torrentclients"
	torrentclientsmodels "seanime/internal/parked/torrentclients/models"
	"seanime/internal/shared/sqlitex"
)

// parkedModules builds the skeletons of the parked features (internal/parked, see
// docs/architecture/overview.md, "Parking a feature"). They are switched off: they only mount
// their old routes, which answer 501 feature_parked, so the web and the TV app keep the same API.
// They start after the active modules.
func parkedModules() []Module {
	return []Module{
		discord.New(),             // Discord rich presence (S-16a)
		report.New(),              // issue reports (S-16a)
		libraryexplorer.New(),     // the library explorer (S-16a)
		extensionplayground.New(), // the extension playground (S-16a)
		offline.New(),             // offline mode (S-16a)
		onlinestream.New(),        // online streaming (S-16a)
		manga.New(),               // the manga reader (S-16a)
		torrentclients.New(),      // the torrent clients (S-16a)
		autodownloader.New(),      // the auto-downloader (S-16a)
		mediaplayers.New(),        // the desktop media players and manual tracking (S-16c)
		scanner.New(),             // the local library scanner (S-16b)
		mpvcore.New(),             // the desktop app's mpv core (S-16c)
		nakama.New(),              // Nakama, watch together (S-16c)
	}
}

// serverLocalAccountCollection reads the anime collection of Seanime's "no account" mode from the
// parked offline database (<offlineDir>/local.db), for the profile importer's
// "server-local-account" source (kept by the owner's decision when offline mode was parked).
// ok is false when there is none or the database can't be read.
func serverLocalAccountCollection(offlineDir string) (*anilist.AnimeCollection, bool) {
	db, err := offlinemodels.Open(offlineDir)
	if err != nil {
		return nil, false
	}
	defer func() { _ = db.Close() }()
	collection, ok, err := db.SimulatedAnimeCollection()
	if err != nil || !ok {
		return nil, false
	}
	return collection, true
}

// parkedDatabaseModels lists the GORM models of the parked features whose tables live in
// seanime.db, by feature; core passes them to the app database so those tables keep being
// migrated and keep their data (internal/database/db can't import internal/parked). Each feature
// has its own versioned migrations (refactor step S-20).
func parkedDatabaseModels() []sqlitex.OwnedModels {
	return []sqlitex.OwnedModels{
		{Owner: "parked/onlinestream", Models: onlinestreammodels.All()},
		{Owner: "parked/manga", Models: mangamodels.All()},
		{Owner: "parked/torrentclients", Models: torrentclientsmodels.All()},
		{Owner: "parked/autodownloader", Models: autodownloadermodels.All()},
		{Owner: "parked/scanner", Models: scannermodels.All()},
	}
}
