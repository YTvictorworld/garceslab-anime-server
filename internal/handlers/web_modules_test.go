package handlers

import (
	"seanime/internal/core"
	"seanime/internal/host/legacyapp"
	"seanime/internal/modules/system"

	"github.com/labstack/echo/v4"
)

// testWebModules builds the modules whose routes moved from internal/handlers into modules, as
// internal/host's newWebModules does (refactor step S-19 (b)): their /api/v1 routes, and what the
// route setup takes from them (the event websocket, the status).
type testWebModules struct {
	system *system.Module
}

func newTestWebModules(app *core.App) *testWebModules {
	return &testWebModules{
		system: system.New(system.Deps{
			App:          legacyapp.New(app),
			Security:     NewLegacySecurity(app),
			Profiles:     NewLegacyProfileHooks(app),
			ClientEvents: (&Handler{App: app}).HandleClientEvents,
		}),
	}
}

func (w *testWebModules) routes(v1 *echo.Group) {
	w.system.Routes(v1)
}

func (w *testWebModules) setup(mods ModuleRoutes) ModuleRoutes {
	mods.Events = w.system.Events
	mods.Status = w.system.Status
	return mods
}
