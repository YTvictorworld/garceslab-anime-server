package sqlite

import (
	"seanime/internal/database/models"

	"gorm.io/gorm/clause"
)

// GetLatestLocalFiles returns the latest row of local files (internal/database/db_bridge
// unmarshals and caches it).
func (db *SeanimeDBStore) GetLatestLocalFiles() (*models.LocalFiles, error) {
	var res models.LocalFiles
	err := db.gormdb.Last(&res).Error
	if err != nil {
		return nil, err
	}
	return &res, nil
}

////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (db *SeanimeDBStore) UpsertLocalFiles(lfs *models.LocalFiles) (*models.LocalFiles, error) {
	err := db.gormdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		UpdateAll: true,
	}).Create(lfs).Error

	if err != nil {
		return nil, err
	}
	return lfs, nil
}

func (db *SeanimeDBStore) InsertLocalFiles(lfs *models.LocalFiles) (*models.LocalFiles, error) {
	err := db.gormdb.Create(lfs).Error

	if err != nil {
		return nil, err
	}
	return lfs, nil
}

////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
