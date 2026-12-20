package host

import (
	"seanime/internal/core"
	"seanime/internal/handlers"
	"seanime/internal/host/legacyapp"
	"seanime/internal/modules/profiles"
	"seanime/internal/modules/security"
	"seanime/internal/modules/settings"
	"seanime/internal/modules/system"

	"github.com/labstack/echo/v4"
)

// webModules are the modules whose routes moved from internal/handlers (refactor step S-19 (b)).
// Their routes read the legacy app through an adapter (internal/host/legacyapp), and the request
// checks and profile hooks still in internal/handlers through its bridges, until those move too.
// The normal server and the mobile server both mount them.
type webModules struct {
	// profileHooks are the profiles module's hooks the other modules' routes call (they do
	// nothing on a server without profiles).
	profileHooks *profiles.Hooks
	security     *security.Module
	system       *system.Module
	settings     *settings.Module
}

// newWebModules builds the modules on app.
func newWebModules(app *core.App) *webModules {
	legacy := legacyapp.New(app)
	w := &webModules{}
	// The status, which the login and the settings saves answer with, is the system module's
	// (built below; the modules call it only when they answer a request).
	status := func(c echo.Context) any { return w.system.Status(c) }
	w.profileHooks = profiles.NewHooks(profilesModuleOf(app), legacy, status)
	profileHooks := w.profileHooks
	// The security module's checks are one value for the whole server: its failed-login and
	// websocket limits count the requests of every route.
	w.security = security.New(security.Deps{
		App:    legacy,
		Status: status,
	})
	guards := w.security.Guards()
	w.system = system.New(system.Deps{
		App:          legacy,
		Security:     guards,
		Profiles:     profileHooks,
		ClientEvents: (&handlers.Handler{App: app}).HandleClientEvents,
	})
	w.settings = settings.New(settings.Deps{
		App:      legacy,
		Security: guards,
		Profiles: profileHooks,
		Status:   status,
	})
	return w
}

// guards is the security module's checks, which the other modules' routes get as their ports.
func (w *webModules) guards() *security.Guards { return w.security.Guards() }

// list returns the modules, in start order.
func (w *webModules) list() []Module {
	return []Module{w.security, w.system, w.settings}
}

// routeSetup adds what the route setup takes from these modules (the security checks and
// server-wide middleware, the profile hooks, the event websocket) to mods.
func (w *webModules) routeSetup(mods handlers.ModuleRoutes) handlers.ModuleRoutes {
	mods.Security = w.guards()
	mods.ProfileHooks = w.profileHooks
	mods.Events = w.system.Events
	return mods
}
