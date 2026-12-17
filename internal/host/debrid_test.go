package host

import (
	"seanime/internal/database/db"
	"seanime/internal/util"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The stores host creates for the app database include the debrid settings ones (refactor step
// S-13), and the database caches in them.
func TestNewSettingsStoresHasTheDebridStores(t *testing.T) {
	stores := newSettingsStores()
	require.NotNil(t, stores.App)
	require.NotNil(t, stores.Debrid)
	require.NotNil(t, stores.DummyDebrid)

	database, err := db.NewDatabaseWithOptions(t.TempDir(), "host_debrid_test", util.NewLogger(), db.Options{
		SettingsStore:            stores.App,
		DebridSettingsStore:      stores.Debrid,
		DummyDebridSettingsStore: stores.DummyDebrid,
	})
	require.NoError(t, err)
	assert.Same(t, stores.Debrid, database.DebridSettingsStore())
	assert.Same(t, stores.DummyDebrid, database.DummyDebridSettingsStore())
}

// newDebridProviders (the bridge core.NewApp calls) builds the debrid module's providers.
func TestNewDebridProvidersBuildsTheModulesProviders(t *testing.T) {
	logger := util.NewLogger()
	database, err := db.NewDatabaseWithOptions(t.TempDir(), "host_debrid_test", logger, db.Options{})
	require.NoError(t, err)

	providers := newDebridProviders(logger, database, false)
	p, ok := providers.NewProvider("torbox")
	require.True(t, ok)
	assert.Equal(t, "torbox", p.GetSettings().ID)
	_, ok = providers.NewProvider("dummy")
	assert.False(t, ok, "the dummy provider needs its feature flag")
}
