package sqlite

import (
	"seanime/internal/database/models"
	sharedsettings "seanime/internal/shared/settings"
	"sync"

	"github.com/rs/zerolog"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store reads and writes the debrid module's tables in seanime.db that the legacy code uses: the
// debrid settings (debrid_settings), the dummy provider's settings (dummy_debrid_settings) and the
// torrents sent to the debrid service (debrid_torrent_items). It was the debrid part of
// internal/database/db.Database until refactor step S-19 (c); the app database of the legacy code
// (db.Database) uses it. The module's own table is TransferHashes'.
type Store struct {
	gormdb *gorm.DB
	Logger *zerolog.Logger
	// debridSettings and dummyDebridSettings cache the debrid settings and the dummy debrid
	// settings (refactor step S-13: they were the package variables CurrentDebridSettings and
	// CurrentDummyDebridSettings).
	debridSettings      *sharedsettings.Store[models.DebridSettings]
	dummyDebridSettings *sharedsettings.Store[models.DummyDebridSettings]
	// debridSaveMu serialises the saves of the debrid settings: each save reads the stored API
	// key, merges it and writes (#288), and two saves interleaved could bring back a key the other
	// one removed.
	debridSaveMu sync.Mutex
	// testHookMerged is called by a save right after it merged the stored API key (tests).
	testHookMerged func()
}

// NewStore builds the store on seanime.db (gormdb), caching the debrid settings and the dummy
// debrid settings in the given stores (nil: new, empty ones; internal/host passes the server's).
func NewStore(gormdb *gorm.DB, logger *zerolog.Logger, debridSettings *sharedsettings.Store[models.DebridSettings], dummyDebridSettings *sharedsettings.Store[models.DummyDebridSettings]) *Store {
	if debridSettings == nil {
		debridSettings = sharedsettings.NewStore[models.DebridSettings]()
	}
	if dummyDebridSettings == nil {
		dummyDebridSettings = sharedsettings.NewStore[models.DummyDebridSettings]()
	}
	return &Store{gormdb: gormdb, Logger: logger, debridSettings: debridSettings, dummyDebridSettings: dummyDebridSettings}
}

// OnKeyMergedForTests sets the function a save of the debrid settings calls right after it merged
// the stored API key (nil: none). Only tests use it, before any save runs.
func (db *Store) OnKeyMergedForTests(f func()) { db.testHookMerged = f }

// The debrid settings and the dummy debrid settings are cached in the Database's stores
// (internal/shared/settings), which internal/host creates and passes in (refactor step S-13).
// They used to be the package variables CurrentDebridSettings and CurrentDummyDebridSettings,
// read and written without a lock (#201). The caching rules didn't change: Upsert caches the
// caller's value; GetDebridSettings never caches what it reads, GetDummyDebridSettings caches its
// first read.

// DebridSettingsStore is the store that caches the debrid settings of this database.
func (db *Store) DebridSettingsStore() *sharedsettings.Store[models.DebridSettings] {
	return db.debridSettings
}

// DummyDebridSettingsStore is the store that caches the dummy debrid settings of this database.
func (db *Store) DummyDebridSettingsStore() *sharedsettings.Store[models.DummyDebridSettings] {
	return db.dummyDebridSettings
}

// SaveDebridSettingsKeepingKey saves debrid settings a client or a plugin sent, which never hold
// the stored API key (#277): an empty key keeps the stored one, a new one replaces it and
// ClearApiKey removes it (models.DebridSettings.KeepStoredApiKey).
// The read, the merge and the write happen under one lock, so two saves never interleave.
func (db *Store) SaveDebridSettingsKeepingKey(settings *models.DebridSettings) (*models.DebridSettings, error) {
	db.debridSaveMu.Lock()
	defer db.debridSaveMu.Unlock()
	prev, _ := db.GetDebridSettings()
	settings.KeepStoredApiKey(prev)
	if db.testHookMerged != nil {
		db.testHookMerged()
	}
	return db.upsertDebridSettingsLocked(settings)
}

func (db *Store) UpsertDebridSettings(settings *models.DebridSettings) (*models.DebridSettings, error) {
	db.debridSaveMu.Lock()
	defer db.debridSaveMu.Unlock()
	return db.upsertDebridSettingsLocked(settings)
}

// upsertDebridSettingsLocked is UpsertDebridSettings for a caller that holds debridSaveMu.
func (db *Store) upsertDebridSettingsLocked(settings *models.DebridSettings) (*models.DebridSettings, error) {
	err := db.gormdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		UpdateAll: true,
	}).Create(settings).Error

	if err != nil {
		db.Logger.Error().Err(err).Msg("db: Failed to save debrid settings in the database")
		return nil, err
	}

	db.debridSettings.Set(settings)

	db.Logger.Debug().Msg("db: Debrid settings saved")
	return settings, nil
}

func (db *Store) GetDebridSettings() (*models.DebridSettings, bool) {

	if cached := db.debridSettings.Get(); cached != nil {
		return cached, true
	}

	var settings models.DebridSettings
	err := db.gormdb.Where("id = ?", 1).First(&settings).Error
	if err != nil {
		return nil, false
	}
	return &settings, true
}

func (db *Store) UpsertDummyDebridSettings(settings *models.DummyDebridSettings) (*models.DummyDebridSettings, error) {
	settings.ID = 1
	err := db.gormdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		UpdateAll: true,
	}).Create(settings).Error

	if err != nil {
		db.Logger.Error().Err(err).Msg("db: Failed to save dummy debrid settings in the database")
		return nil, err
	}

	db.dummyDebridSettings.Set(settings)

	db.Logger.Debug().Msg("db: Dummy debrid settings saved")
	return settings, nil
}

func (db *Store) GetDummyDebridSettings() (*models.DummyDebridSettings, bool) {
	if cached := db.dummyDebridSettings.Get(); cached != nil {
		return cached, true
	}

	var settings models.DummyDebridSettings
	err := db.gormdb.Where("id = ?", 1).First(&settings).Error
	if err != nil {
		return nil, false
	}
	db.dummyDebridSettings.Set(&settings)
	return &settings, true
}
