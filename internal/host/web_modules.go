package host

import (
	"seanime/internal/core"
	"seanime/internal/handlers"
	"seanime/internal/host/legacyapp"
	"seanime/internal/modules/security"
	"seanime/internal/modules/system"

	"github.com/labstack/echo/v4"
)

// webModules are the modules whose routes moved from internal/handlers (refactor step S-19 (b)).
// Their routes read the legacy app through an adapter (internal/host/legacyapp), and the request
// checks and profile hooks still in internal/handlers through its bridges, until those move too.
// The normal server and the mobile server both mount them.
type webModules struct {
	security *security.Module
	system   *system.Module
}

// newWebModules builds the modules on app.
func newWebModules(app *core.App) *webModules {
	legacy := legacyapp.New(app)
	profileHooks := handlers.NewLegacyProfileHooks(app)
	w := &webModules{}
	// The security module's checks are one value for the whole server: its failed-login and
	// websocket limits count the requests of every route.
	w.security = security.New(security.Deps{
		App: legacy,
		// The login answers with the status, which the system module builds (built next).
		Status: func(c echo.Context) any { return w.system.Status(c) },
	})
	guards := w.security.Guards()
	w.system = system.New(system.Deps{
		App:          legacy,
		Security:     guards,
		Profiles:     profileHooks,
		ClientEvents: (&handlers.Handler{App: app}).HandleClientEvents,
	})
	return w
}

// guards is the security module's checks, which the other modules' routes get as their ports.
func (w *webModules) guards() *security.Guards { return w.security.Guards() }

// list returns the modules, in start order.
func (w *webModules) list() []Module {
	return []Module{w.security, w.system}
}

// routeSetup adds what the route setup takes from these modules (the security checks and
// server-wide middleware, the event websocket, the status) to mods.
func (w *webModules) routeSetup(mods handlers.ModuleRoutes) handlers.ModuleRoutes {
	mods.Security = w.guards()
	mods.Events = w.system.Events
	mods.Status = w.system.Status
	return mods
}
