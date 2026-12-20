// Package sqlite is the releases module's tables in seanime.db: the server's auto-select profile
// (auto_select_profiles). The queries were internal/database/db_bridge's until refactor step
// S-19 (c), unchanged; db_bridge still adds the per-profile hooks around them.
package sqlite

import (
	"seanime/internal/database/models"
	"seanime/internal/modules/catalog/contracts/anime"
	"seanime/internal/shared/sqlitex"

	"github.com/goccy/go-json"
	"gorm.io/gorm"
)

// AutoSelectProfile is a row of auto_select_profiles: the server's auto-select profile, as JSON.
// There is at most one row.
type AutoSelectProfile struct {
	models.BaseModel
	Value []byte `gorm:"column:value" json:"value"`
}

func (AutoSelectProfile) TableName() string { return "auto_select_profiles" }

// Store reads and writes auto_select_profiles. The app database of the legacy code
// (internal/database/db.Database) uses it.
type Store struct {
	gormdb *gorm.DB
}

// NewStore builds the store on seanime.db (gormdb).
func NewStore(gormdb *gorm.DB) *Store { return &Store{gormdb: gormdb} }

// GetGlobalAutoSelectProfile returns the global (server) autoselect profile (profiles-hook).
func (db *Store) GetGlobalAutoSelectProfile() (*anime.AutoSelectProfile, error) {
	var res AutoSelectProfile
	err := db.gormdb.First(&res).Error
	if err != nil {
		if sqlitex.IsRecordNotFound(err) {
			return &anime.AutoSelectProfile{}, nil
		}
		return nil, err
	}

	// Unmarshal the data
	var profile anime.AutoSelectProfile
	if err := json.Unmarshal(res.Value, &profile); err != nil {
		return nil, err
	}
	profile.DbID = res.ID

	return &profile, nil
}

// SaveAutoSelectProfile saves or updates the autoselect profile
// Since there's only one profile at all time, this will create or update it
func (db *Store) SaveAutoSelectProfile(profile *anime.AutoSelectProfile) error {
	// Marshal the data
	bytes, err := json.Marshal(profile)
	if err != nil {
		return err
	}

	// Check if a profile already exists
	var existing AutoSelectProfile
	err = db.gormdb.First(&existing).Error

	if sqlitex.IsRecordNotFound(err) {
		// Create new profile
		return db.gormdb.Create(&AutoSelectProfile{
			Value: bytes,
		}).Error
	} else if err != nil {
		return err
	}

	// Update existing profile
	return db.gormdb.Model(&AutoSelectProfile{}).
		Where("id = ?", existing.ID).
		Update("value", bytes).Error
}

// DeleteAutoSelectProfile deletes the autoselect profile
func (db *Store) DeleteAutoSelectProfile() error {
	return db.gormdb.Where("1 = 1").Delete(&AutoSelectProfile{}).Error
}
