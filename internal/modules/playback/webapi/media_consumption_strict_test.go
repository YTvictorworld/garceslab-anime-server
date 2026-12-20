package webapi

// The media routes don't use the strict mode's local-only boundary (this was in internal/handlers'
// local_security_test.go until refactor step S-19 (b)).

import (
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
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
	app := &core.App{Config: &core.Config{}}
	app.Config.Server.Password = "configured"
	h := newTestWebHandler(app)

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
		directstream := NewHandler(nil, nil, Ports{
			ClientID:                  security.RequestClientID,
			MediaConsumptionGuard:     h.Security.GuardMediaConsumption,
			StrictFilesystemPathGuard: h.Security.GuardStrictFilesystemPath,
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
