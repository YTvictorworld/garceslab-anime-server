package releases

import (
	releasessqlite "seanime/internal/modules/releases/infrastructure/sqlite"
	"seanime/internal/shared/sqlitex"
)

// SeanimeDBTables are the releases module's tables in seanime.db (auto_select_profiles) with the
// owner's versioned migrations (refactor step S-20; registered here since S-19 (c)). The owner's
// name and its versions never change.
func SeanimeDBTables() sqlitex.OwnedModels {
	return sqlitex.OwnedModels{Owner: "releases", Models: []any{&releasessqlite.AutoSelectProfile{}}}
}

// NewSeanimeDBStore builds the releases module's table code on seanime.db. internal/host gives it
// to the legacy app database (internal/database/db).
func NewSeanimeDBStore(handle *sqlitex.DB) *releasessqlite.Store {
	return releasessqlite.NewStore(handle.Gorm())
}
