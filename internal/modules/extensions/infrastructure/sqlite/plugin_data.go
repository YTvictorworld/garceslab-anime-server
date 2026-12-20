// Package sqlite holds the extensions module's tables (table_owners.txt): plugin_data, the
// plugins' $storage data (refactor step S-18b; the plugin API wrote it with GORM itself).
package sqlite

import (
	"errors"
	"seanime/internal/database/db"
	"seanime/internal/database/models"

	"gorm.io/gorm"
)

// PluginDataStore reads and writes the plugin_data rows, one per plugin, in the app's database.
// It implements the plugin API's PluginDataStore (application/plugin).
type PluginDataStore struct{}

// Get returns the row of pluginID; found is false when there is none.
func (PluginDataStore) Get(database *db.Database, pluginID string) (data *models.PluginData, found bool, err error) {
	var row models.PluginData
	if err := database.Handle().Gorm().Where("plugin_id = ?", pluginID).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return &row, true, nil
}

// Create inserts a new row.
func (PluginDataStore) Create(database *db.Database, data *models.PluginData) error {
	return database.Handle().Gorm().Create(data).Error
}

// Save writes a row (all its fields).
func (PluginDataStore) Save(database *db.Database, data *models.PluginData) error {
	return database.Handle().Gorm().Save(data).Error
}

// DeleteAll deletes every row of pluginID.
func (PluginDataStore) DeleteAll(database *db.Database, pluginID string) error {
	return database.Handle().Gorm().Where("plugin_id = ?", pluginID).Delete(&models.PluginData{}).Error
}
