package db

import (
	"seanime/internal/database/models"
	sharedsettings "seanime/internal/shared/settings"
	"seanime/internal/shared/sqlitex"

	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

// Database is the app database (seanime.db) as the legacy code (core.App and the code it builds)
// uses it. Since refactor step S-19 (c) internal/host opens the file and runs its migrations
// (internal/host/seanimedb) and builds it with New.
type Database struct {
	handle         *sqlitex.DB
	gormdb         *gorm.DB
	Logger         *zerolog.Logger
	cleanupManager *CleanupManager
	// The modules' parts (Parts): their methods are the Database's.
	AppSettings
	CatalogTables
	LibraryTables
	ReleasesTables
	DebridTables
	PlaybackTables
}

func (db *Database) Gorm() *gorm.DB {
	return db.gormdb
}

// Handle returns the open seanime.db, for the modules whose own tables are in it.
func (db *Database) Handle() *sqlitex.DB {
	return db.handle
}

// Close closes seanime.db.
func (db *Database) Close() error {
	return db.handle.Close()
}

// Options are the settings stores of New. A nil store means a new, empty one.
type Options struct {
	// SettingsStore is the store of the app settings, the one internal/host created for the
	// server (refactor step S-07). internal/host gives it to the settings module's part.
	SettingsStore *sharedsettings.Store[models.Settings]
	// DebridSettingsStore and DummyDebridSettingsStore are the stores of the debrid settings and
	// the dummy debrid settings.
	DebridSettingsStore      *sharedsettings.Store[models.DebridSettings]
	DummyDebridSettingsStore *sharedsettings.Store[models.DummyDebridSettings]
	// MediastreamSettingsStore is the store of the transcoding settings (refactor step S-15 (d)).
	MediastreamSettingsStore *sharedsettings.Store[models.MediastreamSettings]
}

// New builds the app database on handle, an open seanime.db whose migrations have run, from the
// modules' parts (internal/host/seanimedb.Open).
func New(handle *sqlitex.DB, logger *zerolog.Logger, opts Options, parts Parts) *Database {

	database := &Database{
		handle:         handle,
		gormdb:         handle.Gorm(),
		Logger:         logger,
		AppSettings:    parts.AppSettings,
		CatalogTables:  parts.Catalog,
		LibraryTables:  parts.Library,
		ReleasesTables: parts.Releases,
		DebridTables:   parts.Debrid,
		PlaybackTables: parts.Playback,
	}

	// Initialize cleanup manager
	database.cleanupManager = NewCleanupManager(database.Logger, parts.Library.TrimLocalFileEntries, parts.Playback.TrimTorrentstreamHistory)

	return database
}

// RunDatabaseCleanup runs all database cleanup operations
func (db *Database) RunDatabaseCleanup() {
	db.cleanupManager.RunAllCleanupOperations()
}
