package db

import (
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/database/models"
	sharedsettings "seanime/internal/shared/settings"
	"sync"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/rs/zerolog"
	"github.com/samber/mo"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// dsnPragmas are run on every new connection by the glebarez/modernc driver, which only reads
// `_pragma=` (plus `_time_format`, `_txlock`). Seanime wrote mattn-style options here
// (`_busy_timeout=30000&_journal_mode=WAL&_synchronous=NORMAL&_cache_size=1000&_foreign_keys=on`)
// and the driver ignored all of them, so seanime.db really ran in rollback-journal mode
// (DELETE) with synchronous=FULL and a 5 s busy timeout: every save created, fsynced and
// deleted a `-journal` file (issue #162). Foreign keys stay off and the cache size stays the
// default, as they always were in practice.
const dsnPragmas = "_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"

type Database struct {
	gormdb           *gorm.DB
	Logger           *zerolog.Logger
	CurrMediaFillers mo.Option[map[int]*MediaFillerItem]
	cleanupManager   *CleanupManager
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
}

func (db *Database) Gorm() *gorm.DB {
	return db.gormdb
}

// NewDatabase opens the database with its own, empty settings cache (tests and tools).
func NewDatabase(appDataDir, dbName string, logger *zerolog.Logger) (*Database, error) {
	return NewDatabaseWithSettingsStore(appDataDir, dbName, logger, nil)
}

// NewDatabaseWithSettingsStore opens the database and keeps the app settings in settingsStore,
// the store internal/host created for the server (refactor step S-07). A nil store means a new,
// empty one.
func NewDatabaseWithSettingsStore(appDataDir, dbName string, logger *zerolog.Logger, settingsStore *sharedsettings.Store[models.Settings]) (*Database, error) {
	return NewDatabaseWithOptions(appDataDir, dbName, logger, Options{SettingsStore: settingsStore})
}

// Options are the optional parts of NewDatabaseWithOptions.
type Options struct {
	// SettingsStore is the store of the app settings; nil means a new, empty one.
	SettingsStore *sharedsettings.Store[models.Settings]
	// DebridSettingsStore and DummyDebridSettingsStore are the stores of the debrid settings and
	// the dummy debrid settings; nil means a new, empty one.
	DebridSettingsStore      *sharedsettings.Store[models.DebridSettings]
	DummyDebridSettingsStore *sharedsettings.Store[models.DummyDebridSettings]
	// MediastreamSettingsStore is the store of the transcoding settings; nil means a new, empty
	// one (refactor step S-15 (d)).
	MediastreamSettingsStore *sharedsettings.Store[models.MediastreamSettings]
	// ExtraModels are migrated with the app's own models: the models of the parked features
	// (internal/parked/<x>/models) and of the modules' own tables (the debrid module's
	// debrid_transfer_hashes, S-13), which internal/host passes in so their tables stay in
	// seanime.db (refactor step S-16a). This package can't import them.
	ExtraModels []any
}

// NewDatabaseWithOptions opens the database with opts.
func NewDatabaseWithOptions(appDataDir, dbName string, logger *zerolog.Logger, opts Options) (*Database, error) {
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

	// Set the SQLite database path
	var sqlitePath string
	if os.Getenv("TEST_ENV") == "true" || appDataDir == "" {
		sqlitePath = ":memory:"
	} else {
		sqlitePath = filepath.Join(appDataDir, dbName+".db")
	}

	// Connect to the SQLite database with optimized settings
	db, err := gorm.Open(sqlite.Open(sqlitePath+"?"+dsnPragmas), &gorm.Config{
		Logger: gormlogger.New(
			logger,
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

	// Configure connection pool
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}

	sqlDB.SetMaxOpenConns(3)
	sqlDB.SetMaxIdleConns(2)
	sqlDB.SetConnMaxLifetime(time.Hour)

	// Migrate tables
	err = migrateTables(db, opts.ExtraModels...)
	if err != nil {
		logger.Fatal().Err(err).Msg("db: Failed to perform auto migration")
		return nil, err
	}

	logger.Info().Str("name", fmt.Sprintf("%s.db", dbName)).Msg("db: Database instantiated")

	database := &Database{
		gormdb:           db,
		Logger:           logger,
		CurrMediaFillers: mo.None[map[int]*MediaFillerItem](),
		settings:         settingsStore,

		debridSettings:      debridSettingsStore,
		dummyDebridSettings: dummyDebridSettingsStore,
		mediastreamSettings: mediastreamSettingsStore,

		torrentstreamSettings: sharedsettings.NewStore[models.TorrentstreamSettings](),
	}

	// Initialize cleanup manager
	database.cleanupManager = NewCleanupManager(database.gormdb, database.Logger)

	return database, nil
}

// MigrateTables performs auto migration on the database
func migrateTables(db *gorm.DB, extraModels ...any) error {
	if len(extraModels) > 0 {
		if err := db.AutoMigrate(extraModels...); err != nil {
			return err
		}
	}
	err := db.AutoMigrate(
		&models.LocalFiles{},
		&models.Settings{},
		&models.Account{},
		&models.Mal{},
		&models.AutoSelectProfile{},
		&models.SilencedMediaEntry{},
		&models.Theme{},
		&models.PlaylistEntry{}, // Legacy playlists
		&models.Playlist{},
		&models.TorrentstreamSettings{},
		&models.TorrentstreamHistory{},
		&models.MediastreamSettings{},
		&models.MediaFiller{},
		&models.DebridSettings{},
		&models.DummyDebridSettings{},
		&models.DebridTorrentItem{},
		&models.PluginData{},
		&models.CustomSourceCollection{},
		&models.CustomSourceIdentifier{},
		&models.MediaMetadataParent{},
		//&models.MangaChapterContainer{},
	)
	if err != nil {

		return err
	}

	return nil
}

// RunDatabaseCleanup runs all database cleanup operations
func (db *Database) RunDatabaseCleanup() {
	db.cleanupManager.RunAllCleanupOperations()
}
