package sqlite

import (
	"errors"
	"seanime/internal/database/models"

	"gorm.io/gorm"
)

func (db *Store) GetDebridTorrentItems() ([]*models.DebridTorrentItem, error) {
	var res []*models.DebridTorrentItem
	err := db.gormdb.Find(&res).Error
	if err != nil {
		return nil, err
	}

	return res, nil
}

func (db *Store) GetDebridTorrentItemByDbId(dbId uint) (*models.DebridTorrentItem, error) {
	var res models.DebridTorrentItem
	err := db.gormdb.First(&res, dbId).Error
	if err != nil {
		return nil, err
	}

	return &res, nil
}

func (db *Store) GetDebridTorrentItemByTorrentItemId(tId string) (*models.DebridTorrentItem, error) {
	var res *models.DebridTorrentItem
	err := db.gormdb.Where("torrent_item_id = ?", tId).First(&res).Error
	if err != nil {
		return nil, err
	}

	return res, nil
}

func (db *Store) InsertDebridTorrentItem(item *models.DebridTorrentItem) error {
	err := db.gormdb.Create(item).Error
	if err != nil {
		return err
	}
	return nil
}

func (db *Store) UpsertDebridTorrentItem(item *models.DebridTorrentItem) error {
	var existing models.DebridTorrentItem
	err := db.gormdb.Where("torrent_item_id = ?", item.TorrentItemID).First(&existing).Error
	if err == nil {
		item.ID = existing.ID
		item.CreatedAt = existing.CreatedAt
		return db.gormdb.Save(item).Error
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	return db.gormdb.Create(item).Error
}

func (db *Store) DeleteDebridTorrentItemByDbId(dbId uint) error {
	return db.gormdb.Delete(&models.DebridTorrentItem{}, dbId).Error
}

func (db *Store) DeleteDebridTorrentItemByTorrentItemId(tId string) error {
	return db.gormdb.Where("torrent_item_id = ?", tId).Delete(&models.DebridTorrentItem{}).Error
}

func (db *Store) UpdateDebridTorrentItemByDbId(dbId uint, item *models.DebridTorrentItem) error {
	// Save the data
	return db.gormdb.Model(&models.DebridTorrentItem{}).Where("id = ?", dbId).Updates(item).Error
}
