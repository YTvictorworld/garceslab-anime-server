package mobile

import (
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/database/models"
	"strings"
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
	// The playlist manager is the module's too (S-15 (d)); core starts it through the parts.
	require.NotNil(t, app.PlaybackParts())
	assert.NotNil(t, app.PlaybackParts().StartPlaylists, "playlist manager")
	assert.NotNil(t, app.MediastreamRepository, "transcoder")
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

// The debrid stream and direct stream routes (start, cancel, the local file, the stream bytes,
// the attachments, the subtitle conversion) are mounted on the mobile server too. Refactor step
// S-15 (d) moves them from the legacy handlers into the playback module; mobile must keep them.
func TestMobileRoutesIncludeTheStreamRoutes(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)

	app := newApp(core.SeanimeFlags{DataDir: dataDir})
	t.Cleanup(app.Cleanup)
	e := core.NewEchoApp(app, &WebFS)
	initRoutes(app, e)

	mounted := map[string]bool{}
	for _, r := range e.Routes() {
		mounted[r.Method+" "+r.Path] = true
	}
	for _, route := range []string{
		"POST /api/v1/debrid/stream/start",
		"POST /api/v1/debrid/stream/cancel",
		"POST /api/v1/directstream/play/localfile",
		"GET /api/v1/directstream/stream",
		"HEAD /api/v1/directstream/stream",
		"GET /api/v1/directstream/att/*",
		"POST /api/v1/directstream/subs/convert-subs",
	} {
		assert.True(t, mounted[route], route)
	}

	// The parked desktop player answer comes from the stream start's handler, not a 404.
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:43211/api/v1/debrid/stream/start", strings.NewReader(`{"playbackType":"default"}`))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusNotImplemented, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "feature_parked")
}

// The extension routes were legacy handlers, mounted for mobile too; since S-18b they are the
// extensions module's, and the mobile server still mounts them.
func TestMobileRoutesIncludeTheExtensionRoutes(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)

	app := newApp(core.SeanimeFlags{DataDir: dataDir})
	t.Cleanup(app.Cleanup)
	require.NotNil(t, app.ExtensionRepository, "extension repository")
	e := core.NewEchoApp(app, &WebFS)
	initRoutes(app, e)

	mounted := map[string]bool{}
	for _, r := range e.Routes() {
		mounted[r.Method+" "+r.Path] = true
	}
	for _, route := range []string{
		"GET /api/v1/extensions/list",
		"POST /api/v1/extensions/all",
		"POST /api/v1/extensions/external/install",
		"POST /api/v1/extensions/plugin-permissions/grant",
		"GET /api/v1/extensions/plugin-settings",
	} {
		assert.True(t, mounted[route], route)
	}
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:43211/api/v1/extensions/plugin-settings", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "pinnedTrayPluginIds")
}
