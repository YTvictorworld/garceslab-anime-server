package store

import (
	"context"

	"gorm.io/gorm"
)

// MigrateToForTest applies the old list up to version v, as a build of that version did (tests
// of the per-module split, refactor step S-20).
func MigrateToForTest(db *gorm.DB, v int) error {
	return applyMigrations(context.Background(), db, migrations[:v])
}
