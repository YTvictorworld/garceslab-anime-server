package settings

import (
	"seanime/internal/database/models"
	"seanime/internal/modules/settings/infrastructure/sqlite"
	sharedsettings "seanime/internal/shared/settings"
	"seanime/internal/shared/sqlitex"

	"github.com/rs/zerolog"
)

// SeanimeDBTables are the settings module's tables in seanime.db (settings, themes) with the
// owner's versioned migrations (refactor step S-20; registered here since S-19 (c)). The owner's
// name and its versions in schema_versions never change.
func SeanimeDBTables() sqlitex.OwnedModels {
	return sqlitex.OwnedModels{Owner: "settings", Models: []any{&models.Settings{}, &models.Theme{}}, Later: []sqlitex.Migration{
		// #337 dropped gorm's default:true from rich_presence_use_media_title_status. On a
		// file whose settings version 1 ran before that (version 1 runs only once), the column
		// still has DEFAULT true; GORM's AutoMigrate of the settings model rebuilds the table
		// without it, keeping every row and value: the same rebuild the server does on a file
		// that never ran versioned migrations. Where the DEFAULT is already gone it does nothing.
		{Version: 2, Name: "settings without the DEFAULT of rich_presence_use_media_title_status (#337)", Apply: sqlitex.AutoMigrate(&models.Settings{})},
	}}
}

// NewSeanimeDBStore builds the settings module's table code on seanime.db, caching the app
// settings in store (the one internal/host created for the server; nil: a new one). internal/host
// gives it to the legacy app database (internal/database/db).
func NewSeanimeDBStore(handle *sqlitex.DB, logger *zerolog.Logger, store *sharedsettings.Store[models.Settings]) *sqlite.Store {
	return sqlite.NewStore(handle.Gorm(), logger, store)
}
