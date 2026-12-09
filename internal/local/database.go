package local

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	sharedsettings "seanime/internal/shared/settings"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type Database struct {
	gormdb *gorm.DB
	logger *zerolog.Logger
	// settings caches the offline-mode settings; see database_helpers.go.
	settings *sharedsettings.Store[Settings]
}

// newLocalSyncDatabase opens the offline-mode database. settingsStore is the store
// internal/host created (refactor step S-07); nil means a new, empty one.
func newLocalSyncDatabase(appDataDir, dbName string, logger *zerolog.Logger, settingsStore *sharedsettings.Store[Settings]) (*Database, error) {
	if settingsStore == nil {
		settingsStore = sharedsettings.NewStore[Settings]()
	}

	// Set the SQLite database path
	var sqlitePath string
	if os.Getenv("TEST_ENV") == "true" {
		sqlitePath = ":memory:"
	} else {
		sqlitePath = filepath.Join(appDataDir, dbName+".db")
	}

	// Connect to the SQLite database
	db, err := gorm.Open(sqlite.Open(sqlitePath), &gorm.Config{
		Logger: gormlogger.New(
			log.New(os.Stdout, "\r\n", log.LstdFlags),
			gormlogger.Config{
				SlowThreshold:             time.Second,
				LogLevel:                  gormlogger.Error,
				IgnoreRecordNotFoundError: true,
				ParameterizedQueries:      false,
				Colorful:                  true,
			},
		),
	})
	if err != nil {
		return nil, err
	}

	// Migrate tables
	err = migrateTables(db)
	if err != nil {
		logger.Fatal().Err(err).Msg("local platform: Failed to perform auto migration")
		return nil, err
	}

	logger.Info().Str("name", fmt.Sprintf("%s.db", dbName)).Msg("local platform: Database instantiated")

	return &Database{
		gormdb:   db,
		logger:   logger,
		settings: settingsStore,
	}, nil
}

// MigrateTables performs auto migration on the database
func migrateTables(db *gorm.DB) error {
	err := db.AutoMigrate(
		&Settings{},
		&LocalCollection{},
		&SimulatedCollection{},
		&AnimeSnapshot{},
		&MangaSnapshot{},
		&TrackedMedia{},
	)
	if err != nil {
		return err
	}

	return nil
}
