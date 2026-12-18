package host

import (
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/handlers"
	"seanime/internal/modules/profiles/contracts/sessions"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The playback module's routes (the per-device manual tracking, refactor step S-15) through the
// real composition: core.NewApp with run.go's options (appConfigOptions, so newPlayback builds the
// module), then newModuleSet and the legacy route setup as startAppLoop mounts them. The routes
// must be there (they were legacy routes before S-15), and the module's ClientID port must read
// the client the request's identity middleware resolved. It fails if activeModules stops adding
// deps.Playback, or if playbackPorts loses the ClientID port.
func TestHostWiringMountsThePlaybackModulesRoutes(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)

	app := core.NewApp(appConfigOptions(core.SeanimeFlags{DataDir: dataDir}, nil), nil)
	t.Cleanup(app.Cleanup)
	require.NotNil(t, app.PlaybackParts(), "core.NewApp built the playback module")
	require.True(t, playbackModuleOf(app).PlaylistsStarted(), "core started the module's playlist manager (S-15 (d))")

	set := newModuleSet(app)
	t.Cleanup(func() { _ = set.stop() })
	e := echo.New()
	e.JSONSerializer = &core.CustomJSONSerializer{}
	handlers.InitRoutesWithModules(app, e, set.routeSetup())
	s := &wiredServer{t: t, e: e}

	// The three routes are mounted on the server.
	mounted := map[string]bool{}
	for _, r := range e.Routes() {
		mounted[r.Method+" "+r.Path] = true
	}
	for _, path := range []string{
		"/api/v1/playback-manager/sync-current-progress",
		"/api/v1/playback-manager/manual-tracking/start",
		"/api/v1/playback-manager/manual-tracking/cancel",
	} {
		assert.True(t, mounted["POST "+path], path)
	}
	// The debrid stream and direct stream routes (S-15 (d) moves them into the module).
	for _, route := range playbackModuleRoutes() {
		assert.True(t, mounted[route], route)
	}

	// A start reaches the module's handler, behind the same middleware as the legacy routes (a
	// body it can't read stops it before any AniList call).
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:43211/api/v1/playback-manager/manual-tracking/start", strings.NewReader("{"))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	assert.NotEqual(t, http.StatusNotFound, rec.Code, rec.Body.String())
	assert.NotEqual(t, http.StatusMethodNotAllowed, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "Not Found")

	// The cancel ends the session of the client the request comes from (the ClientID port), and
	// only that one.
	viewers := app.ViewerSessions()
	require.NotNil(t, viewers, "the normal server has viewer sessions")
	client := s.clientHeaders()
	other := s.clientHeaders()
	clientID := client.Get("X-Seanime-Client-Id")
	otherID := other.Get("X-Seanime-Client-Id")
	require.NotEqual(t, clientID, otherID)
	for _, id := range []string{clientID, otherID} {
		_, err := viewers.Acquire(sessions.AcquireRequest{ClientID: id, MediaID: 21, Episode: 1, Device: "test"})
		require.NoError(t, err)
	}

	cancel := func(h http.Header) *httptest.ResponseRecorder {
		return s.call("http", http.MethodPost, "/api/v1/playback-manager/manual-tracking/cancel", h,
			map[string]any{"mediaId": 21, "episodeNumber": 1})
	}
	rec = cancel(client)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	_, ok := viewers.Get(clientID)
	assert.False(t, ok, "the requesting client's session ended")
	_, ok = viewers.Get(otherID)
	assert.True(t, ok, "another client's session is untouched")
}

// playbackModuleRoutes are the debrid stream and direct stream routes ("METHOD path") the server
// mounts, wherever they live (legacy handlers before S-15 (d), the playback module after).
func playbackModuleRoutes() []string {
	return []string{
		"POST /api/v1/debrid/stream/start",
		"POST /api/v1/debrid/stream/cancel",
		"POST /api/v1/directstream/play/localfile",
		"GET /api/v1/directstream/stream",
		"HEAD /api/v1/directstream/stream",
		"GET /api/v1/directstream/att/*",
		"POST /api/v1/directstream/subs/convert-subs",
	}
}
