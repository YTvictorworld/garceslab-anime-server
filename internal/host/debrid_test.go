package host

import (
	"seanime/internal/core"
	"seanime/internal/database/db"
	"seanime/internal/host/seanimedb"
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

	database, err := seanimedb.Open(t.TempDir(), "host_debrid_test", util.NewLogger(), seanimedb.Options{Database: db.Options{
		SettingsStore:            stores.App,
		DebridSettingsStore:      stores.Debrid,
		DummyDebridSettingsStore: stores.DummyDebrid,
	}})
	require.NoError(t, err)
	assert.Same(t, stores.Debrid, database.DebridSettingsStore())
	assert.Same(t, stores.DummyDebrid, database.DummyDebridSettingsStore())
}

// The stores include the transcoding settings one (refactor step S-15 (d), #205's follow-up), and
// core.NewApp gives it to the app database, which caches the transcoding settings in it.
func TestNewSettingsStoresHasTheTranscodingStore(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)

	opts := appConfigOptions(core.SeanimeFlags{DataDir: dataDir}, nil)
	require.NotNil(t, opts.Settings.Mediastream)
	app := core.NewApp(opts, nil)
	t.Cleanup(app.Cleanup)
	assert.Same(t, opts.Settings.Mediastream, app.Database.MediastreamSettingsStore())
	cached, found := app.Database.GetMediastreamSettings()
	require.True(t, found, "NewApp saved the default transcoding settings")
	assert.Same(t, opts.Settings.Mediastream.Get(), cached, "and cached them in the host's store")
	assert.Equal(t, "ffmpeg", cached.FfmpegPath, "with the default executable paths filled in")
	require.NotNil(t, app.MediastreamRepository, "core got the playback module's transcoder")
}

// newDebridProviders (the bridge core.NewApp calls) builds the debrid module's providers.
func TestNewDebridProvidersBuildsTheModulesProviders(t *testing.T) {
	logger := util.NewLogger()
	database, err := seanimedb.Open(t.TempDir(), "host_debrid_test", logger, seanimedb.Options{})
	require.NoError(t, err)

	providers := newDebridProviders(logger, database, false)
	p, ok := providers.NewProvider("torbox")
	require.True(t, ok)
	assert.Equal(t, "torbox", p.GetSettings().ID)
	_, ok = providers.NewProvider("dummy")
	assert.False(t, ok, "the dummy provider needs its feature flag")
}
