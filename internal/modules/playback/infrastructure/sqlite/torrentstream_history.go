package sqlite

import (
	"seanime/internal/database/models"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"

	"github.com/goccy/go-json"
)

// TorrentstreamHistory (torrentstream_histories) is used by both torrent streaming and debrid
// streaming to store the last selected batch that was used for each media. It was in
// internal/database/models until refactor step S-19 (c).
type TorrentstreamHistory struct {
	models.BaseModel
	MediaId           int    `gorm:"column:media_id" json:"mediaId"`
	Torrent           []byte `gorm:"column:torrent" json:"torrent"`
	BatchEpisodeFiles []byte `gorm:"column:batch_episode_files" json:"batchEpisodeFiles"`
}

func (TorrentstreamHistory) TableName() string { return "torrentstream_histories" }

func (db *Store) GetTorrentstreamHistory(mId int) (*hibiketorrent.AnimeTorrent, *hibiketorrent.BatchEpisodeFiles, error) {
	var history TorrentstreamHistory
	if err := db.gormdb.Where("media_id = ?", mId).First(&history).Error; err != nil {
		return nil, nil, err
	}

	var torrent hibiketorrent.AnimeTorrent
	if err := json.Unmarshal(history.Torrent, &torrent); err != nil {
		return nil, nil, err
	}

	var files *hibiketorrent.BatchEpisodeFiles
	if len(history.BatchEpisodeFiles) > 0 {
		_ = json.Unmarshal(history.BatchEpisodeFiles, &files)
	}

	return &torrent, files, nil
}

func (db *Store) InsertTorrentstreamHistory(mId int, torrent *hibiketorrent.AnimeTorrent, files *hibiketorrent.BatchEpisodeFiles) error {
	if torrent == nil {
		return nil
	}

	// Marshal the data
	bytes, err := json.Marshal(torrent)
	if err != nil {
		return err
	}

	var filesBytes []byte
	if files != nil {
		filesBytes, err = json.Marshal(files)
		if err != nil {
			return err
		}
	}

	// Get current history
	var history TorrentstreamHistory
	if err := db.gormdb.Where("media_id = ?", mId).First(&history).Error; err == nil {
		// Update the history
		history.Torrent = bytes
		history.BatchEpisodeFiles = filesBytes
		return db.gormdb.Save(&history).Error
	}

	return db.gormdb.Create(&TorrentstreamHistory{
		MediaId:           mId,
		Torrent:           bytes,
		BatchEpisodeFiles: filesBytes,
	}).Error
}

func (db *Store) DeleteTorrentstreamHistory(mId int) error {
	if mId == 0 {
		return nil
	}

	return db.gormdb.Where("media_id = ?", mId).Delete(&TorrentstreamHistory{}).Error
}

// TrimTorrentstreamHistory keeps the 40 most recently used torrent stream history entries when
// there are more than 50 (the database cleanup at startup). It was the cleanup manager's
// (internal/database/db) until refactor step S-19 (c), unchanged.
func (db *Store) TrimTorrentstreamHistory() {
	var count int64
	err := db.gormdb.Model(&TorrentstreamHistory{}).Count(&count).Error
	if err != nil {
		db.Logger.Error().Err(err).Msg("database: Failed to count torrent stream history entries")
		return
	}
	if count > 50 {
		var idsToDelete []uint
		err = db.gormdb.Model(&TorrentstreamHistory{}).
			Select("id").
			Order("updated_at ASC").
			Limit(int(count-40)).
			Pluck("id", &idsToDelete).Error
		if err != nil {
			db.Logger.Error().Err(err).Msg("database: Failed to get torrent stream history IDs to delete")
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
				err = db.gormdb.Delete(&TorrentstreamHistory{}, batch).Error
				if err != nil {
					db.Logger.Error().Err(err).Msg("database: Failed to delete old torrent stream history entries")
					return // Exit on first error
				}
			}
			db.Logger.Debug().Int("deleted", len(idsToDelete)).Msg("database: Deleted old torrent stream history entries")
		}
	}
}
