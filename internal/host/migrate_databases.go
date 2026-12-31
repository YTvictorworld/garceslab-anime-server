package host

import (
	"context"
	"fmt"
	"seanime/internal/host/seanimedb"
	"seanime/internal/modules/profiles"
	settings "seanime/internal/modules/profiles/contracts/settings"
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
	database, err := seanimedb.Open(dataDir, "seanime", logger, seanimedb.Options{Extra: databaseModels()})
	if err != nil {
		return fmt.Errorf("seanime.db: %w", err)
	}
	// profiles.db's version 3 copies the server's viewer settings into every profile (#101): they
	// are read now, before seanime.db closes.
	defaults := viewerDefaultsOf(database)
	var viewerDefaults *settings.ProfileSettings
	if defaults != nil {
		viewerDefaults = defaults()
	}
	_ = database.Close()

	path, err := profiles.ProfilesDBPath(dataDir)
	if err != nil {
		return err
	}
	profilesDB, err := sqlitex.Open(path, profiles.ProfilesDBConnOptions())
	if err != nil {
		return fmt.Errorf("profiles.db: %w", err)
	}
	defer func() { _ = profilesDB.Close() }()
	if err := sqlitex.Migrate(context.Background(), profilesDB.Gorm(), profilesDBSchemasWith(func() *settings.ProfileSettings { return viewerDefaults })...); err != nil {
		return fmt.Errorf("profiles.db: %w", err)
	}
	return nil
}
