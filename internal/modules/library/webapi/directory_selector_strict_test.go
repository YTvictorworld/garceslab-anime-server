package webapi

// The folder picker refuses another machine in strict mode (it was in internal/handlers'
// local_security_test.go until refactor step S-19 (b)).

import (
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/host/legacyapp"
	"seanime/internal/modules/security"
	sec "seanime/internal/security"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
)

func TestHandleDirectorySelectorStrictMode(t *testing.T) {
	t.Cleanup(func() {
		sec.SetSecureMode("")
	})

	sec.SetSecureMode(sec.SecureModeStrict)
	app := legacyapp.New(&core.App{Config: &core.Config{}})
	h := NewWebHandler(WebDeps{App: app, Security: security.New(security.Deps{App: app}).Guards()})
	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/directory-selector", strings.NewReader(`{"input":"/tmp"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	err := h.HandleDirectorySelector(c)
	assert.ErrorIs(t, err, security.ErrGuardResponseWritten)
	assert.Equal(t, http.StatusForbidden, rec.Code)
}
