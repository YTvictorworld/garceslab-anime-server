package debrid

import (
	"seanime/internal/database/models"
	debridsqlite "seanime/internal/modules/debrid/infrastructure/sqlite"
	sharedsettings "seanime/internal/shared/settings"
	"seanime/internal/shared/sqlitex"

	"github.com/rs/zerolog"
)

// SeanimeDBTables are the debrid tables in seanime.db that every server and the mobile server
// migrate (debrid_settings, dummy_debrid_settings, debrid_torrent_items), with the owner's
// versioned migrations (refactor step S-20; registered here since S-19 (c)). The module's own
// table (Models: debrid_transfer_hashes) is added by the normal server only, first in the same
// owner's version 1, as before. The owner's name and its versions never change.
func SeanimeDBTables() sqlitex.OwnedModels {
	return sqlitex.OwnedModels{Owner: "debrid", Models: []any{&models.DebridSettings{}, &models.DummyDebridSettings{}, &models.DebridTorrentItem{}}}
}

// NewSeanimeDBStore builds the debrid table code the legacy code uses on seanime.db, caching the
// debrid settings and the dummy debrid settings in the given stores (nil: new ones). internal/host
// gives it to the legacy app database (internal/database/db).
func NewSeanimeDBStore(handle *sqlitex.DB, logger *zerolog.Logger, debridSettings *sharedsettings.Store[models.DebridSettings], dummyDebridSettings *sharedsettings.Store[models.DummyDebridSettings]) *debridsqlite.Store {
	return debridsqlite.NewStore(handle.Gorm(), logger, debridSettings, dummyDebridSettings)
}
