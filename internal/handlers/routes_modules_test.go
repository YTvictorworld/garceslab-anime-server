package handlers

import (
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/database/db"
	"seanime/internal/events"
	"seanime/internal/modules/system/contracts/features"
	"seanime/internal/util"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInitRoutesWithModulesMountsUnderAPIv1WithTheSameMiddleware(t *testing.T) {
	// Garceslab Anime refactor S-06: the routes internal/host mounts for the modules sit in the
	// same /api/v1 group as the legacy routes, behind the same middleware (here, the server
	// password).
	useFreshAuthFailureLimits(t)
	logger := zerolog.Nop()
	t.Setenv("TEST_ENV", "true")
	database, err := db.NewDatabase("", "seanime", &logger)
	require.NoError(t, err)
	parts := openTestProfiles(t, t.TempDir(), events.NewMockWSEventManager(&logger), &logger)
	app := &core.App{
		Config:               &core.Config{},
		Logger:               &logger,
		Database:             database,
		FeatureManager:       features.NewFeatureManager(&logger, nil, false),
		ClientIdentitySecret: "test-client-identity-secret",
		Profiles:             parts.Service,
		ProfilesParts:        parts,
	}
	app.Config.Server.Password = "test-password"
	app.ServerPasswordHash = util.HashSHA256Hex("test-password")

	moduleCalls := 0
	mounted := 0
	e := echo.New()
	e.JSONSerializer = &core.CustomJSONSerializer{}
	InitRoutesWithModules(app, e, ModuleRoutes{V1: func(v1 *echo.Group) {
		mounted++
		v1.GET("/module-probe", func(c echo.Context) error {
			moduleCalls++
			return c.String(http.StatusOK, "module")
		})
	}})
	require.Equal(t, 1, mounted, "the modules' routes are mounted once")

	call := func(path, token string) int {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = "192.0.2.10:1234"
		if token != "" {
			req.Header.Set("X-Seanime-Token", token)
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec.Code
	}

	// Without the password: refused like a legacy route, and the module's handler never runs.
	legacy := call("/api/v1/settings", "")
	module := call("/api/v1/module-probe", "")
	assert.NotEqual(t, http.StatusOK, legacy)
	assert.Equal(t, legacy, module)
	assert.Equal(t, 0, moduleCalls)

	// With it: the module's handler answers.
	assert.Equal(t, http.StatusOK, call("/api/v1/module-probe", app.ServerPasswordHash))
	assert.Equal(t, 1, moduleCalls)
	// Not mounted anywhere else.
	assert.Equal(t, http.StatusNotFound, call("/module-probe", app.ServerPasswordHash))
}

func TestInitRoutesStillServesTheLegacyRoutes(t *testing.T) {
	// InitRoutes is InitRoutesWithModules without modules: the legacy routes are all there.
	logger := zerolog.Nop()
	app := &core.App{Config: &core.Config{}, Logger: &logger}
	e := echo.New()
	InitRoutes(app, e)
	withModules := echo.New()
	InitRoutesWithModules(app, withModules, ModuleRoutes{})
	assert.Equal(t, len(e.Routes()), len(withModules.Routes()))
	// The routes still here (refactor step S-19 (b) moves them into their modules, group by group;
	// the parked features' routes are mounted by internal/host).
	assert.NotEmpty(t, e.Routes())
}
