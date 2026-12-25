package webapi

// Playing a stream through the server (the browser's player) from outside the home network needs
// a server password (#100): the torrent and debrid stream starts refuse it with PASSWORD_REQUIRED
// before doing anything. The debrid start through the viewer sessions is tested in internal/host
// (remote_playback_test.go).

import (
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/modules/security"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func startRequest(path, body, remote string) (*http.Request, *httptest.ResponseRecorder) {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.RemoteAddr = remote
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	return req, httptest.NewRecorder()
}

func TestTorrentStreamThroughTheServerFromOutsideNeedsAPassword(t *testing.T) {
	e := echo.New()
	h := newTestWebHandler(&core.App{Config: &core.Config{}})

	req, rec := startRequest("/api/v1/torrentstream/start", `{"mediaId":1,"episodeNumber":1,"playbackType":"nativeplayer","clientId":"web-1"}`, "100.64.1.10:50000")
	err := h.HandleTorrentstreamStartStream(e.NewContext(req, rec))
	require.ErrorIs(t, err, security.ErrGuardResponseWritten)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "PASSWORD_REQUIRED")
	assert.NotContains(t, rec.Body.String(), "100.64.1.10", "the answer doesn't echo the address")

	// The same start from the home network passes the check (it would then start the stream).
	req, rec = startRequest("/api/v1/torrentstream/start", "", "192.168.1.20:50000")
	assert.NoError(t, h.Security.GuardRemoteServerPlayback(e.NewContext(req, rec)))
}

func TestDebridStreamThroughTheServerFromOutsideNeedsAPassword(t *testing.T) {
	e := echo.New()
	app := &core.App{Config: &core.Config{}}
	guards := newTestWebHandler(app).Security
	// No viewer sessions: a start that passed the check would panic on them, so reaching the
	// answer proves the check ran first.
	h := NewHandler(nil, nil, Ports{RemotePlaybackGuard: guards.GuardRemoteServerPlayback})

	req, rec := startRequest("/api/v1/debrid/stream/start", `{"mediaId":1,"episodeNumber":1,"playbackType":"nativeplayer","clientId":"web-1"}`, "[fd7a:115c:a1e0::5]:50000")
	err := h.HandleDebridStartStream(e.NewContext(req, rec))
	require.ErrorIs(t, err, security.ErrGuardResponseWritten)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "PASSWORD_REQUIRED")

	// With a server password, the password middleware has checked the request: allowed.
	app.Config.Server.Password = "configured"
	req, rec = startRequest("/api/v1/debrid/stream/start", "", "100.64.1.10:50000")
	assert.NoError(t, guards.GuardRemoteServerPlayback(e.NewContext(req, rec)))
}
