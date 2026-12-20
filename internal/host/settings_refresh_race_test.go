package host

import (
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/database/models"
	"seanime/internal/handlers"
	"sync"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Regression test for #318: a settings save replaces the settings in use (InitOrRefreshModules)
// while requests read them. The app settings and the transcoding, torrent streaming and debrid
// settings were plain fields of core.App, written and read without synchronisation; with -race
// this test reported the request reading h.App.Settings while InitOrRefreshModules wrote it.
func TestSettingsRefreshWhileRequestsReadThem(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)

	app := core.NewApp(appConfigOptions(core.SeanimeFlags{DataDir: dataDir}, nil), nil)
	t.Cleanup(app.Cleanup)
	_, err := app.Database.UpsertSettings(&models.Settings{
		BaseModel:   models.BaseModel{ID: 1},
		Library:     &models.LibrarySettings{},
		MediaPlayer: &models.MediaPlayerSettings{},
	})
	require.NoError(t, err)
	app.InitOrRefreshModules()
	require.NotNil(t, app.Settings(), "the settings in use after the first refresh")

	set := newModuleSet(app)
	t.Cleanup(func() { _ = set.stop() })
	e := echo.New()
	e.JSONSerializer = &core.CustomJSONSerializer{}
	handlers.InitRoutesWithModules(app, e, set.routeSetup())

	get := func(path string) int {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:43211"+path, nil)
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec.Code
	}

	var wg sync.WaitGroup
	wg.Add(3)
	go func() { // what every settings save does
		defer wg.Done()
		for range 20 {
			app.InitOrRefreshModules()
			app.InitOrRefreshDebridSettings()
		}
	}()
	go func() { // reads the app settings (the library folders)
		defer wg.Done()
		for range 20 {
			get("/api/v1/mediastream/local-subtitles?path=/nonexistent/episode.mkv")
		}
	}()
	go func() { // reads the transcoding, torrent streaming and debrid settings
		defer wg.Done()
		for range 20 {
			assert.Equal(t, http.StatusOK, get("/api/v1/status"))
		}
	}()
	wg.Wait()
}
