package extension_repo

import (
	"seanime/internal/database/db"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"testing"
)

// pluginCharacterizationEnv is the database the plugin API characterization tests give their
// plugin, and how they remove a plugin's data the way uninstalling it does.
type pluginCharacterizationEnv struct {
	database *db.Database
}

func newPluginCharacterizationEnv(t *testing.T) *pluginCharacterizationEnv {
	t.Helper()
	return &pluginCharacterizationEnv{database: testutil.NewTestEnv(t).MustNewDatabase(util.NewLogger())}
}

// dropPluginData removes a plugin's data as uninstalling it does (Repository.deletePluginData).
func (e *pluginCharacterizationEnv) dropPluginData(id string) {
	r := &Repository{logger: util.NewLogger()}
	r.deletePluginData(id)
}
