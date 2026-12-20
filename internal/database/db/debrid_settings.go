package db

import (
	"seanime/internal/database/models"
	sharedsettings "seanime/internal/shared/settings"

	"gorm.io/gorm/clause"
)

// testHookDebridMerged is called by a debrid settings save right after it merged the stored API
// key into what it saves (tests).
var testHookDebridMerged func()

// The debrid settings and the dummy debrid settings are cached in the Database's stores
// (internal/shared/settings), which internal/host creates and passes in (refactor step S-13).
// They used to be the package variables CurrentDebridSettings and CurrentDummyDebridSettings,
// read and written without a lock (#201). The caching rules didn't change: Upsert caches the
// caller's value; GetDebridSettings never caches what it reads, GetDummyDebridSettings caches its
// first read.

// DebridSettingsStore is the store that caches the debrid settings of this database.
func (db *Database) DebridSettingsStore() *sharedsettings.Store[models.DebridSettings] {
	return db.debridSettings
}

// DummyDebridSettingsStore is the store that caches the dummy debrid settings of this database.
func (db *Database) DummyDebridSettingsStore() *sharedsettings.Store[models.DummyDebridSettings] {
	return db.dummyDebridSettings
}

// SaveDebridSettingsKeepingKey saves debrid settings a client or a plugin sent, which never hold
// the stored API key (#277): an empty key keeps the stored one, a new one replaces it and
// ClearApiKey removes it (models.DebridSettings.KeepStoredApiKey).
// The read, the merge and the write happen under one lock, so two saves never interleave.
func (db *Database) SaveDebridSettingsKeepingKey(settings *models.DebridSettings) (*models.DebridSettings, error) {
	db.debridSaveMu.Lock()
	defer db.debridSaveMu.Unlock()
	prev, _ := db.GetDebridSettings()
	settings.KeepStoredApiKey(prev)
	if testHookDebridMerged != nil {
		testHookDebridMerged()
	}
	return db.upsertDebridSettingsLocked(settings)
}

func (db *Database) UpsertDebridSettings(settings *models.DebridSettings) (*models.DebridSettings, error) {
	db.debridSaveMu.Lock()
	defer db.debridSaveMu.Unlock()
	return db.upsertDebridSettingsLocked(settings)
}

// upsertDebridSettingsLocked is UpsertDebridSettings for a caller that holds debridSaveMu.
func (db *Database) upsertDebridSettingsLocked(settings *models.DebridSettings) (*models.DebridSettings, error) {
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

func (db *Database) GetDebridSettings() (*models.DebridSettings, bool) {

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

func (db *Database) UpsertDummyDebridSettings(settings *models.DummyDebridSettings) (*models.DummyDebridSettings, error) {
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

func (db *Database) GetDummyDebridSettings() (*models.DummyDebridSettings, bool) {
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
