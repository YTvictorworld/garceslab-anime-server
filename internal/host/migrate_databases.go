package host

import (
	"context"
	"fmt"
	"seanime/internal/database/db"
	"seanime/internal/profiles/store"
	"seanime/internal/shared/sqlitex"

	"github.com/rs/zerolog"
)

// MigrateDatabases runs the versioned migrations of seanime.db and profiles.db in dataDir exactly
// as the server does when it starts (refactor step S-20), and nothing else, then closes them.
// cmd/migrate-databases uses it to try the migrations on a copy of a real data folder
// (scripts/migrations-check.sh). Never point it at a running server's folder.
func MigrateDatabases(dataDir string, logger *zerolog.Logger) error {
	if dataDir == "" {
		return fmt.Errorf("migrate databases: no data folder")
	}
	database, err := db.NewDatabaseWithOptions(dataDir, "seanime", logger, db.Options{Schemas: db.Schemas(databaseModels()...)})
	if err != nil {
		return fmt.Errorf("seanime.db: %w", err)
	}
	if sqlDB, err := database.Gorm().DB(); err == nil {
		_ = sqlDB.Close()
	}

	path, err := store.Path(dataDir)
	if err != nil {
		return err
	}
	profilesDB, err := sqlitex.Open(path, store.ConnOptions())
	if err != nil {
		return fmt.Errorf("profiles.db: %w", err)
	}
	defer func() { _ = profilesDB.Close() }()
	if err := sqlitex.Migrate(context.Background(), profilesDB.Gorm(), profilesDBSchemas()...); err != nil {
		return fmt.Errorf("profiles.db: %w", err)
	}
	return nil
}
