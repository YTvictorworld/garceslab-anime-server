// Package sqlite is the playback module's tables in seanime.db: the transcoding settings
// (mediastream_settings, owner "playback") and the torrent streaming tables
// (torrentstream_settings and torrentstream_histories, owner "parked/torrentstream": the torrent
// streaming routes and the debrid streams that also use the history are the playback module's).
// The code was internal/database/db's and internal/database/db_bridge's until refactor step
// S-19 (c), unchanged.
package sqlite

import (
	"seanime/internal/database/models"
	sharedsettings "seanime/internal/shared/settings"

	"github.com/rs/zerolog"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store reads and writes the playback module's tables in seanime.db (see the package doc). It was
// the playback part of internal/database/db.Database; the app database of the legacy code
// (db.Database) uses it.
type Store struct {
	gormdb *gorm.DB
	Logger *zerolog.Logger
	// mediastreamSettings caches the transcoding settings (refactor step S-15 (d): it was the
	// package variable CurrMediastreamSettings, under a mutex since #205).
	mediastreamSettings *sharedsettings.Store[models.MediastreamSettings]
	// torrentstreamSettings caches the torrent streaming settings (#304: it was the package
	// variable CurrTorrentstreamSettings, shared by every Database in the process).
	torrentstreamSettings *sharedsettings.Store[models.TorrentstreamSettings]
}

// NewStore builds the store on seanime.db (gormdb), caching the transcoding settings in
// mediastreamSettings (nil: a new, empty store; internal/host passes the server's).
func NewStore(gormdb *gorm.DB, logger *zerolog.Logger, mediastreamSettings *sharedsettings.Store[models.MediastreamSettings]) *Store {
	if mediastreamSettings == nil {
		mediastreamSettings = sharedsettings.NewStore[models.MediastreamSettings]()
	}
	return &Store{
		gormdb:                gormdb,
		Logger:                logger,
		mediastreamSettings:   mediastreamSettings,
		torrentstreamSettings: sharedsettings.NewStore[models.TorrentstreamSettings](),
	}
}

// The transcoding (mediastream) settings are cached in the Database's store
// (internal/shared/settings), which internal/host creates and passes in (refactor step S-15 (d);
// it was the package variable CurrMediastreamSettings, under a lock since #205). The torrent
// streaming settings are cached in a store of their own that each Database creates (#304): they
// were the package variable CurrTorrentstreamSettings, shared by every Database in the process,
// which tests reset between runs while a save from the previous test could still be using it. A
// cached value is shared by every reader: never change it, build a changed copy and save it
// (Upsert) or swap it in (ReplaceCached...).

// MediastreamSettingsStore is the store that caches the transcoding settings of this database.
func (db *Store) MediastreamSettingsStore() *sharedsettings.Store[models.MediastreamSettings] {
	return db.mediastreamSettings
}

func (db *Store) UpsertMediastreamSettings(settings *models.MediastreamSettings) (*models.MediastreamSettings, error) {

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

func (db *Store) GetMediastreamSettings() (*models.MediastreamSettings, bool) {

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
func (db *Store) ReplaceCachedMediastreamSettings(prev, next *models.MediastreamSettings) {
	if prev != nil {
		db.mediastreamSettings.CompareAndSwap(prev, next)
	}
}

func (db *Store) UpsertTorrentstreamSettings(settings *models.TorrentstreamSettings) (*models.TorrentstreamSettings, error) {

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

func (db *Store) GetTorrentstreamSettings() (*models.TorrentstreamSettings, bool) {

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
