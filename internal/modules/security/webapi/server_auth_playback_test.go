package webapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"seanime/internal/core"
	"seanime/internal/host/legacyapp"
	"seanime/internal/util"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// With a server password, a playback session's playlist or segment request (#100) gets through
// only when the playback module says its token is that session's, for that viewer; any other
// request, and any other path with the same token, still needs the password.
func TestPlaybackLinksPassThePasswordCheckOnlyWithTheirOwnToken(t *testing.T) {
	logger := zerolog.Nop()
	app := &core.App{Config: &core.Config{}, Logger: &logger, ServerPasswordHash: util.HashSHA256Hex("server-password")}
	app.Config.Server.Password = "server-password"
	h := NewHandler(Deps{App: legacyapp.New(app)})
	var asked []string
	h.SetPlaybackLinkCheck(func(c echo.Context) bool {
		asked = append(asked, c.Request().URL.Path)
		return c.QueryParam("token") == "good"
	})
	mw := h.OptionalAuthMiddleware(func(c echo.Context) error { return c.NoContent(http.StatusOK) })
	e := echo.New()
	do := func(target string) int {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.RemoteAddr = "192.0.2.10:5000"
		rec := httptest.NewRecorder()
		_ = mw(e.NewContext(req, rec))
		return rec.Code
	}
	require.Equal(t, http.StatusOK, do("/api/v1/playback/hls/s1/master.m3u8?token=good"))
	require.Equal(t, http.StatusUnauthorized, do("/api/v1/playback/hls/s1/master.m3u8?token=bad"))
	require.Equal(t, http.StatusUnauthorized, do("/api/v1/playback/sessions/s1?token=good"), "only the HLS paths")
	require.Equal(t, http.StatusUnauthorized, do("/api/v1/settings?token=good"))
	require.Equal(t, []string{"/api/v1/playback/hls/s1/master.m3u8", "/api/v1/playback/hls/s1/master.m3u8"}, asked)

	h.SetPlaybackLinkCheck(nil)
	require.Equal(t, http.StatusUnauthorized, do("/api/v1/playback/hls/s1/master.m3u8?token=good"))
}
