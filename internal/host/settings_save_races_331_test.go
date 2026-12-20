package host

import (
	"seanime/internal/core"
	"seanime/internal/database/models"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newSettingsSaveTestApp builds the app as the server does, with saved settings that have a
// library folder and an update channel, and refreshes the modules once.
func newSettingsSaveTestApp(t *testing.T) *core.App {
	t.Helper()
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)

	app := core.NewApp(appConfigOptions(core.SeanimeFlags{DataDir: dataDir}, nil), nil)
	t.Cleanup(app.Cleanup)
	_, err := app.Database.UpsertSettings(&models.Settings{
		BaseModel:   models.BaseModel{ID: 1},
		Library:     &models.LibrarySettings{LibraryPath: dataDir, UpdateChannel: "seanime"},
		MediaPlayer: &models.MediaPlayerSettings{},
	})
	require.NoError(t, err)
	app.InitOrRefreshModules()
	return app
}

// Regression test for #331: every settings save (InitOrRefreshModules) wrote App.LibraryDir
// while the tray icon's "Open library" read it. With -race this test reported the read of
// app.LibraryDir racing with the write in InitOrRefreshModules.
func TestLibraryDirReadWhileSettingsAreSaved(t *testing.T) {
	app := newSettingsSaveTestApp(t)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { // what every settings save does
		defer wg.Done()
		for range 20 {
			app.InitOrRefreshModules()
		}
	}()
	go func() { // the tray icon's "Open library"
		defer wg.Done()
		for range 20 {
			assert.NotEmpty(t, app.LibraryDir())
		}
	}()
	wg.Wait()
}

// Regression test for #331: every settings save (InitOrRefreshModules) wrote
// App.Updater.UpdateChannel while the self-update route and the update check read it. With -race
// this test reported the read racing with the write in InitOrRefreshModules.
func TestUpdateChannelReadWhileSettingsAreSaved(t *testing.T) {
	app := newSettingsSaveTestApp(t)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { // what every settings save does
		defer wg.Done()
		for range 20 {
			app.InitOrRefreshModules()
		}
	}()
	go func() { // the self-update route (handlers/releases.go)
		defer wg.Done()
		for range 20 {
			assert.Equal(t, "seanime", app.Updater.UpdateChannel())
		}
	}()
	wg.Wait()
}

// Regression test for #331: every torrent streaming settings save
// (InitOrRefreshTorrentstreamSettings) added one more "shut the torrent streaming down" function
// to the app's cleanups, so the list grew with every save and the shutdown ran once per save.
func TestTorrentstreamSettingsSaveAddsItsCleanupOnce(t *testing.T) {
	app := newSettingsSaveTestApp(t)

	before := len(app.Cleanups)
	for range 5 {
		app.InitOrRefreshTorrentstreamSettings()
	}
	assert.Equal(t, before, len(app.Cleanups), "a torrent streaming settings save adds no cleanup")
}
