package extensions

import (
	"seanime/internal/database/models"
	"seanime/internal/shared/sqlitex"
)

// SeanimeDBTables are the extensions module's tables in seanime.db (plugin_data, the plugins'
// storage) with the owner's versioned migrations (refactor step S-20; registered here since
// S-19 (c)). The owner's name and its versions never change. (The model stays in
// internal/database/models: the plugin API uses it.)
func SeanimeDBTables() sqlitex.OwnedModels {
	return sqlitex.OwnedModels{Owner: "extensions", Models: []any{&models.PluginData{}}}
}
