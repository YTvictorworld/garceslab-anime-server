package sqlite

import (
	"seanime/internal/database/models"

	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

// SeanimeDBStore reads and writes the library's tables in seanime.db: the local files
// (local_files) and the silenced media entries (silenced_media_entries). It was the library's
// part of internal/database/db.Database until refactor step S-19 (c); the app database of the
// legacy code (db.Database) uses it. The legacy playlists' tables are the playlist queries'
// (infrastructure/playlists).
type SeanimeDBStore struct {
	gormdb *gorm.DB
	Logger *zerolog.Logger
}

// NewSeanimeDBStore builds the store on seanime.db (gormdb).
func NewSeanimeDBStore(gormdb *gorm.DB, logger *zerolog.Logger) *SeanimeDBStore {
	return &SeanimeDBStore{gormdb: gormdb, Logger: logger}
}

// TrimLocalFileEntries keeps the 5 latest local file entries when there are more than 10 (the
// database cleanup at startup, and the local files routes). It was the cleanup manager's
// (internal/database/db) until refactor step S-19 (c), unchanged.
func (db *SeanimeDBStore) TrimLocalFileEntries() {
	var count int64
	err := db.gormdb.Model(&models.LocalFiles{}).Count(&count).Error
	if err != nil {
		db.Logger.Error().Err(err).Msg("database: Failed to count local file entries")
		return
	}
	if count > 10 {
		var idsToDelete []uint
		err = db.gormdb.Model(&models.LocalFiles{}).
			Select("id").
			Order("id ASC").
			Limit(int(count-5)).
			Pluck("id", &idsToDelete).Error
		if err != nil {
			db.Logger.Error().Err(err).Msg("database: Failed to get local file IDs to delete")
			return
		}

		if len(idsToDelete) > 0 {
			batchSize := 900
			for i := 0; i < len(idsToDelete); i += batchSize {
				end := i + batchSize
				if end > len(idsToDelete) {
					end = len(idsToDelete)
				}
				batch := idsToDelete[i:end]
				err = db.gormdb.Delete(&models.LocalFiles{}, batch).Error
				if err != nil {
					db.Logger.Error().Err(err).Msg("database: Failed to delete old local file entries")
					return // Exit on first error
				}
			}
			db.Logger.Debug().Int("deleted", len(idsToDelete)).Msg("database: Deleted old local file entries")
		}
	}
}
