package store

import (
	"context"
	catalogsqlite "seanime/internal/modules/catalog/infrastructure/sqlite"
	librarysqlite "seanime/internal/modules/library/infrastructure/sqlite"

	"gorm.io/gorm"
)

// MigrateToForTest applies the old list up to version v, as a build of that version did (tests
// of the per-module split, refactor step S-20).
func MigrateToForTest(db *gorm.DB, v int) error {
	return applyMigrations(context.Background(), db, migrations(testOthers())[:v])
}

// OthersForTest are the library's and the catalog's statements of the old list, as internal/host
// passes them.
func OthersForTest() OtherTables { return testOthers() }

func testOthers() OtherTables {
	return OtherTables{Library: librarysqlite.LegacyProfilesDBTables(), Catalog: catalogsqlite.LegacyProfilesDBTables()}
}
