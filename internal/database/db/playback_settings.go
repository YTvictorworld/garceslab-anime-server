package db

import (
	"seanime/internal/database/models"
	sharedsettings "seanime/internal/shared/settings"

	"gorm.io/gorm/clause"
)

// The transcoding (mediastream) settings are cached in the Database's store
// (internal/shared/settings), which internal/host creates and passes in (refactor step S-15 (d);
// it was the package variable CurrMediastreamSettings, under a lock since #205). The torrent
// streaming settings are cached in a store of their own that each Database creates (#304): they
// were the package variable CurrTorrentstreamSettings, shared by every Database in the process,
// which tests reset between runs while a save from the previous test could still be using it. A
// cached value is shared by every reader: never change it, build a changed copy and save it
// (Upsert) or swap it in (ReplaceCached...).

// MediastreamSettingsStore is the store that caches the transcoding settings of this database.
func (db *Database) MediastreamSettingsStore() *sharedsettings.Store[models.MediastreamSettings] {
	return db.mediastreamSettings
}

func (db *Database) UpsertMediastreamSettings(settings *models.MediastreamSettings) (*models.MediastreamSettings, error) {

	err := db.gormdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		UpdateAll: true,
	}).Create(settings).Error

	if err != nil {
		db.Logger.Error().Err(err).Msg("db: Failed to save media streaming settings in the database")
		return nil, err
	}

	db.mediastreamSettings.Set(settings)

	db.Logger.Debug().Msg("db: Media streaming settings saved")
	return settings, nil

}

func (db *Database) GetMediastreamSettings() (*models.MediastreamSettings, bool) {

	if cached := db.mediastreamSettings.Get(); cached != nil {
		return cached, true
	}

	var settings models.MediastreamSettings
	err := db.gormdb.Where("id = ?", 1).First(&settings).Error

	if err != nil {
		return nil, false
	}
	return &settings, true
}

// ReplaceCachedMediastreamSettings caches next instead of prev, without saving it, if the cache
// still holds prev (a value GetMediastreamSettings returned); otherwise it does nothing. The
// mediastream module uses it to cache the settings with its default executable paths filled in, as
// it did before by changing the cached value in place (#205).
func (db *Database) ReplaceCachedMediastreamSettings(prev, next *models.MediastreamSettings) {
	if prev != nil {
		db.mediastreamSettings.CompareAndSwap(prev, next)
	}
}

func (db *Database) UpsertTorrentstreamSettings(settings *models.TorrentstreamSettings) (*models.TorrentstreamSettings, error) {

	err := db.gormdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		UpdateAll: true,
	}).Create(settings).Error

	if err != nil {
		db.Logger.Error().Err(err).Msg("db: Failed to save torrent streaming settings in the database")
		return nil, err
	}

	db.torrentstreamSettings.Set(settings)

	db.Logger.Debug().Msg("db: Torrent streaming settings saved")
	return settings, nil
}

func (db *Database) GetTorrentstreamSettings() (*models.TorrentstreamSettings, bool) {

	if cached := db.torrentstreamSettings.Get(); cached != nil {
		return cached, true
	}

	var settings models.TorrentstreamSettings
	err := db.gormdb.Where("id = ?", 1).First(&settings).Error

	if err != nil {
		return nil, false
	}
	return &settings, true
}
