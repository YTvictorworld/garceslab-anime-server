package handlers

// The access checks of legacy routes that call the security module's guards (they were in
// local_security_test.go until refactor step S-19 (b) moved the checks into the security module).

import (
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	playbackwebapi "seanime/internal/modules/playback/webapi"
	"seanime/internal/modules/security"
	sec "seanime/internal/security"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
)

func TestMediaConsumptionHandlersDoNotUseStrictLocalOnlyBoundary(t *testing.T) {
	t.Cleanup(func() {
		sec.SetSecureMode("")
	})

	sec.SetSecureMode(sec.SecureModeStrict)
	e := echo.New()
	h := withTestSecurity(&Handler{App: &core.App{Config: &core.Config{}}})
	h.App.Config.Server.Password = "configured"

	t.Run("directstream play local file falls through to binding for authenticated hosted requests", func(t *testing.T) {
		// this should no longer short-circuit on the old strict local-only guard.
		req := httptest.NewRequest(http.MethodPost, "/api/v1/directstream/play/localfile", strings.NewReader(`{"path":`))
		req.Host = "demo.example"
		req.RemoteAddr = "203.0.113.10:51111"
		req.Header.Set("Origin", "https://demo.example")
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)

		// The route is the playback module's since S-15 (d), with the same checks (host's ports).
		directstream := playbackwebapi.NewHandler(nil, nil, playbackwebapi.Ports{
			ClientID:                  RequestClientID,
			MediaConsumptionGuard:     MediaConsumptionGuard(h.App),
			StrictFilesystemPathGuard: StrictFilesystemPathGuard(h.App),
		})
		err := directstream.HandleDirectstreamPlayLocalFile(c)
		assert.NoError(t, err)
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("mediastream request falls through to binding for authenticated hosted requests", func(t *testing.T) {
		// hosted playback requests should hit normal request validation instead of a strict local-only block.
		req := httptest.NewRequest(http.MethodPost, "/api/v1/mediastream/request", strings.NewReader(`{"path":`))
		req.Host = "demo.example"
		req.RemoteAddr = "203.0.113.10:51111"
		req.Header.Set("Origin", "https://demo.example")
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)

		err := h.HandleRequestMediastreamMediaContainer(c)
		assert.NoError(t, err)
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})
}

func TestHandleDirectorySelectorStrictMode(t *testing.T) {
	t.Cleanup(func() {
		sec.SetSecureMode("")
	})

	sec.SetSecureMode(sec.SecureModeStrict)
	h := withTestSecurity(&Handler{App: &core.App{Config: &core.Config{}}})
	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/directory-selector", strings.NewReader(`{"input":"/tmp"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	err := h.HandleDirectorySelector(c)
	assert.ErrorIs(t, err, security.ErrGuardResponseWritten)
	assert.Equal(t, http.StatusForbidden, rec.Code)
}
