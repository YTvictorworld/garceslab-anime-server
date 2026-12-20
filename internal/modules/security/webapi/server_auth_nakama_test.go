package webapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"seanime/internal/core"
	"seanime/internal/database/models"
	"seanime/internal/host/legacyapp"
	"seanime/internal/util"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
)

// TestParkedNakamaPathsDontBypassTheFailedLoginLimit: Nakama is parked, so a request to its
// host paths without the server password is a failed login like any other. Before, a server
// that still had Nakama "enabled as host" saved with an empty host password let these requests
// through to the 501 answer and reset the failed-login counter on each of them, so a client
// could alternate password guesses with them and never reach the limit.
func TestParkedNakamaPathsDontBypassTheFailedLoginLimit(t *testing.T) {
	logger := zerolog.Nop()
	app := &core.App{
		Config:             &core.Config{},
		Logger:             &logger,
		ServerPasswordHash: util.HashSHA256Hex("server-password"),
	}
	app.SetSettings(&models.Settings{
		Nakama: &models.NakamaSettings{Enabled: true, IsHost: true, HostPassword: ""},
	})
	app.Config.Server.Password = "server-password"
	h := NewHandler(Deps{App: legacyapp.New(app)})

	reached := 0
	next := func(c echo.Context) error {
		reached++
		return c.NoContent(http.StatusNotImplemented)
	}
	mw := h.OptionalAuthMiddleware(next)
	e := echo.New()
	do := func(path, token string) int {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = "192.0.2.10:5000"
		if token != "" {
			req.Header.Set("X-Seanime-Token", token)
		}
		rec := httptest.NewRecorder()
		_ = mw(e.NewContext(req, rec))
		return rec.Code
	}

	// A Nakama path without the server password is refused, and the handler is never reached.
	for _, p := range []string{"/api/v1/nakama/host/anime/library", "/api/v1/nakama/ws"} {
		assert.Equal(t, http.StatusUnauthorized, do(p, ""), p)
	}
	assert.Zero(t, reached, "a parked Nakama path must not skip the server password")

	// Alternating wrong guesses with Nakama requests still reaches the failed-login limit.
	got429 := false
	for i := 0; i < maxAuthFailuresPerWindow+2; i++ {
		if do("/api/v1/status-check", "wrong") == http.StatusTooManyRequests {
			got429 = true
			break
		}
		do("/api/v1/nakama/host/anime/library", "")
	}
	assert.True(t, got429, "the failed-login limit must still trigger")
}
