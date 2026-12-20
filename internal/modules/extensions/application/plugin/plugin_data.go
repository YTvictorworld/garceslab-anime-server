package plugin

import (
	"errors"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
)

// PluginDataStore reads and writes the plugins' $storage data: the rows of the plugin_data table,
// one per plugin. The extensions module's infrastructure (infrastructure/sqlite) implements it,
// so the plugin API knows no database library (refactor step S-18b); the app context passes it
// the database core gave.
type PluginDataStore interface {
	// Get returns the row of pluginID; found is false when there is none.
	Get(database *db.Database, pluginID string) (data *models.PluginData, found bool, err error)
	// Create inserts a new row.
	Create(database *db.Database, data *models.PluginData) error
	// Save writes a row (all its fields).
	Save(database *db.Database, data *models.PluginData) error
	// DeleteAll deletes every row of pluginID.
	DeleteAll(database *db.Database, pluginID string) error
}

// errPluginDataNotFound is returned by Storage.getPluginData when the plugin has no row and none
// is created; the callers treat it as empty storage.
var errPluginDataNotFound = errors.New("plugin data not found")
