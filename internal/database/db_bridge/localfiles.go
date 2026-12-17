package db_bridge

import (
	"errors"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/releases/localfile"
	"sync"

	"github.com/goccy/go-json"
	"github.com/samber/mo"
	"gorm.io/gorm"
)

// localFilesCache keeps the latest local files and the id of their row. Requests read and write
// it at the same time (the library and the TV read it while a scan or an edit saves it), so it is
// guarded by a lock.
var localFilesCache struct {
	mu    sync.RWMutex
	files mo.Option[[]*localfile.LocalFile]
	id    uint
}

// LocalFilesCache returns the cached local files and the id of their row.
func LocalFilesCache() (mo.Option[[]*localfile.LocalFile], uint) {
	localFilesCache.mu.RLock()
	defer localFilesCache.mu.RUnlock()
	return localFilesCache.files, localFilesCache.id
}

// SetLocalFilesCache replaces the cached local files (mo.None empties the cache, as a restart
// does).
func SetLocalFilesCache(files mo.Option[[]*localfile.LocalFile], id uint) {
	localFilesCache.mu.Lock()
	defer localFilesCache.mu.Unlock()
	localFilesCache.files, localFilesCache.id = files, id
}

// GetLocalFiles will return the latest local files and the id of the entry.
func GetLocalFiles(db *db.Database) ([]*localfile.LocalFile, uint, error) {

	if files, id := LocalFilesCache(); files.IsPresent() {
		return files.MustGet(), id, nil
	}

	// Get the latest entry
	var res models.LocalFiles
	err := db.Gorm().Last(&res).Error
	if err != nil {
		return nil, 0, err
	}

	// Unmarshal the local files
	lfsBytes := res.Value
	var lfs []*localfile.LocalFile
	if err := json.Unmarshal(lfsBytes, &lfs); err != nil {
		return nil, 0, err
	}

	db.Logger.Debug().Msg("db: Local files retrieved")

	SetLocalFilesCache(mo.Some(lfs), res.ID)

	return lfs, res.ID, nil
}

// SaveLocalFiles will save the local files in the database at the given id.
func SaveLocalFiles(db *db.Database, lfsId uint, lfs []*localfile.LocalFile) ([]*localfile.LocalFile, error) {
	// Marshal the local files
	marshaledLfs, err := json.Marshal(lfs)
	if err != nil {
		return nil, err
	}

	// Save the local files
	ret, err := db.UpsertLocalFiles(&models.LocalFiles{
		BaseModel: models.BaseModel{
			ID: lfsId,
		},
		Value: marshaledLfs,
	})
	if err != nil {
		return nil, err
	}

	// Unmarshal the saved local files
	var retLfs []*localfile.LocalFile
	if err := json.Unmarshal(ret.Value, &retLfs); err != nil {
		return lfs, nil
	}

	SetLocalFilesCache(mo.Some(retLfs), ret.ID)

	return retLfs, nil
}

// InsertLocalFiles will insert the local files in the database at a new entry.
func InsertLocalFiles(db *db.Database, lfs []*localfile.LocalFile) ([]*localfile.LocalFile, error) {

	// Marshal the local files
	bytes, err := json.Marshal(lfs)
	if err != nil {
		return nil, err
	}

	// Save the local files to the database
	ret, err := db.InsertLocalFiles(&models.LocalFiles{
		Value: bytes,
	})

	if err != nil {
		return nil, err
	}

	SetLocalFilesCache(mo.Some(lfs), ret.ID)

	return lfs, nil

}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func GetShelvedLocalFiles(db *db.Database) ([]*localfile.LocalFile, error) {
	var res models.ShelvedLocalFiles
	err := db.Gorm().Last(&res).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}

	lfsBytes := res.Value
	var lfs []*localfile.LocalFile
	if err := json.Unmarshal(lfsBytes, &lfs); err != nil {
		return nil, err
	}

	db.Logger.Debug().Msg("db: Shelved local files retrieved")

	return lfs, nil
}

func SaveShelvedLocalFiles(db *db.Database, lfs []*localfile.LocalFile) error {
	// Marshal the local files
	marshaledLfs, err := json.Marshal(lfs)
	if err != nil {
		return err
	}

	// Save the local files
	ret, err := db.UpsertShelvedLocalFiles(&models.ShelvedLocalFiles{
		BaseModel: models.BaseModel{
			ID: 1,
		},
		Value: marshaledLfs,
	})
	if err != nil {
		return err
	}

	// Unmarshal the saved local files
	var retLfs []*localfile.LocalFile
	if err := json.Unmarshal(ret.Value, &retLfs); err != nil {
		return nil
	}

	return nil
}
