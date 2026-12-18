package mobile

import (
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/database/models"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The mobile server builds core.App itself (newApp, not internal/host's run.go). Before the
// playback module (refactor step S-15) core always built the players and the debrid client; the
// module must still be built for mobile, or saving settings with a media player section (and
// every /directstream, /debrid and /videocore route) panics on a nil player.
func TestNewAppBuildsThePlaybackModuleOnMobile(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)

	app := newApp(core.SeanimeFlags{DataDir: dataDir})
	t.Cleanup(app.Cleanup)

	_, err := app.Database.UpsertSettings(&models.Settings{
		BaseModel:   models.BaseModel{ID: 1},
		Library:     &models.LibrarySettings{},
		MediaPlayer: &models.MediaPlayerSettings{},
	})
	require.NoError(t, err)

	require.NotPanics(t, app.InitOrRefreshModules)
	assert.NotNil(t, app.DirectStreamManager, "direct stream manager")
	assert.NotNil(t, app.VideoCore, "video core")
	assert.NotNil(t, app.MediacoreCoordinator, "media core")
	assert.NotNil(t, app.DebridClientRepository, "debrid client")
}

// The per-device manual tracking routes were legacy handlers, mounted for mobile too; since S-15
// they are the playback module's, and the mobile server still mounts them (not a 404).
func TestMobileRoutesIncludeThePlaybackModulesRoutes(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)

	app := newApp(core.SeanimeFlags{DataDir: dataDir})
	t.Cleanup(app.Cleanup)
	e := core.NewEchoApp(app, &WebFS)
	initRoutes(app, e)

	for _, path := range []string{
		"/api/v1/playback-manager/sync-current-progress",
		"/api/v1/playback-manager/manual-tracking/start",
		"/api/v1/playback-manager/manual-tracking/cancel",
	} {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:43211"+path, nil)
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		// Mobile has no viewer sessions, so they answer 501 feature_parked, as before S-15.
		assert.Equal(t, http.StatusNotImplemented, rec.Code, path)
		assert.Contains(t, rec.Body.String(), "feature_parked", path)
	}
}
