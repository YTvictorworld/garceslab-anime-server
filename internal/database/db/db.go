package db

import (
	"seanime/internal/database/models"
	sharedsettings "seanime/internal/shared/settings"
	"seanime/internal/shared/sqlitex"
	"sync"
	"sync/atomic"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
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
	// settings caches the app settings (GetSettings, UpsertSettings); see settings.go.
	settings *sharedsettings.Store[models.Settings]
	// debridSettings and dummyDebridSettings cache the debrid settings and the dummy debrid
	// settings (refactor step S-13: they were the package variables CurrentDebridSettings and
	// CurrentDummyDebridSettings); see settings.go.
	debridSettings      *sharedsettings.Store[models.DebridSettings]
	dummyDebridSettings *sharedsettings.Store[models.DummyDebridSettings]
	// mediastreamSettings caches the transcoding settings (refactor step S-15 (d): it was the
	// package variable CurrMediastreamSettings, under a mutex since #205).
	mediastreamSettings *sharedsettings.Store[models.MediastreamSettings]
	// torrentstreamSettings caches the torrent streaming settings (#304: it was the package
	// variable CurrTorrentstreamSettings, shared by every Database in the process).
	torrentstreamSettings *sharedsettings.Store[models.TorrentstreamSettings]
	// settingsSaveMu and debridSaveMu serialise the saves of the app settings and of the debrid
	// settings: each save reads the stored secrets, merges them and writes (#288), and two saves
	// interleaved could bring back a secret the other one removed.
	settingsSaveMu sync.Mutex
	debridSaveMu   sync.Mutex
	// accountCache, themeCache and themeCopyCache cache the AniList account, the theme and its copy
	// without the home items. They were package variables, read and written without a lock by
	// concurrent requests and shared by every Database in the process.
	accountCache   atomic.Pointer[models.Account]
	themeCache     atomic.Pointer[models.Theme]
	themeCopyCache atomic.Pointer[models.Theme]
	// mediaFillers caches the media fillers (GetCachedMediaFillers). It was the field
	// CurrMediaFillers, read and written without a lock by concurrent requests.
	mediaFillersMu sync.Mutex
	mediaFillers   mo.Option[map[int]*MediaFillerItem]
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
	// server (refactor step S-07).
	SettingsStore *sharedsettings.Store[models.Settings]
	// DebridSettingsStore and DummyDebridSettingsStore are the stores of the debrid settings and
	// the dummy debrid settings.
	DebridSettingsStore      *sharedsettings.Store[models.DebridSettings]
	DummyDebridSettingsStore *sharedsettings.Store[models.DummyDebridSettings]
	// MediastreamSettingsStore is the store of the transcoding settings (refactor step S-15 (d)).
	MediastreamSettingsStore *sharedsettings.Store[models.MediastreamSettings]
}

// New builds the app database on handle, an open seanime.db whose migrations have run
// (internal/host/seanimedb.Open).
func New(handle *sqlitex.DB, logger *zerolog.Logger, opts Options) *Database {
	settingsStore := opts.SettingsStore
	if settingsStore == nil {
		settingsStore = sharedsettings.NewStore[models.Settings]()
	}
	debridSettingsStore := opts.DebridSettingsStore
	if debridSettingsStore == nil {
		debridSettingsStore = sharedsettings.NewStore[models.DebridSettings]()
	}
	dummyDebridSettingsStore := opts.DummyDebridSettingsStore
	if dummyDebridSettingsStore == nil {
		dummyDebridSettingsStore = sharedsettings.NewStore[models.DummyDebridSettings]()
	}
	mediastreamSettingsStore := opts.MediastreamSettingsStore
	if mediastreamSettingsStore == nil {
		mediastreamSettingsStore = sharedsettings.NewStore[models.MediastreamSettings]()
	}

	database := &Database{
		handle:       handle,
		gormdb:       handle.Gorm(),
		Logger:       logger,
		mediaFillers: mo.None[map[int]*MediaFillerItem](),
		settings:     settingsStore,

		debridSettings:      debridSettingsStore,
		dummyDebridSettings: dummyDebridSettingsStore,
		mediastreamSettings: mediastreamSettingsStore,

		torrentstreamSettings: sharedsettings.NewStore[models.TorrentstreamSettings](),
	}

	// Initialize cleanup manager
	database.cleanupManager = NewCleanupManager(database.gormdb, database.Logger)

	return database
}

// RunDatabaseCleanup runs all database cleanup operations
func (db *Database) RunDatabaseCleanup() {
	db.cleanupManager.RunAllCleanupOperations()
}
