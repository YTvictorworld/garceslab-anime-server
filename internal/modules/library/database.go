package library

import (
	"seanime/internal/database/models"
	librarysqlite "seanime/internal/modules/library/infrastructure/sqlite"
	"seanime/internal/shared/sqlitex"

	"github.com/rs/zerolog"
)

// SeanimeDBTables are the library's tables in seanime.db (local_files, silenced_media_entries and
// the legacy playlists' playlist_entries and playlists), in the order the server always migrated
// them, with the owner's versioned migrations (refactor step S-20; registered here since
// S-19 (c)). The owner's name and its versions never change.
func SeanimeDBTables() sqlitex.OwnedModels {
	return sqlitex.OwnedModels{Owner: "library", Models: []any{
		&models.LocalFiles{}, &models.SilencedMediaEntry{}, &models.PlaylistEntry{} /* legacy playlists */, &models.Playlist{},
	}}
}

// NewSeanimeDBStore builds the library's table code on seanime.db. internal/host gives it to the
// legacy app database (internal/database/db).
func NewSeanimeDBStore(handle *sqlitex.DB, logger *zerolog.Logger) *librarysqlite.SeanimeDBStore {
	return librarysqlite.NewSeanimeDBStore(handle.Gorm(), logger)
}

// ProfilesDBLegacyTables are the statements that create this module's tables in profiles.db in
// the old list of the file, which the profiles module's version 1 runs on a file made before
// refactor step S-20; internal/host passes them to it.
func ProfilesDBLegacyTables() []string { return librarysqlite.LegacyProfilesDBTables() }
