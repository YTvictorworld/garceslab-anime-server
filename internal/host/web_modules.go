package host

import (
	"seanime/internal/core"
	"seanime/internal/handlers"
	"seanime/internal/host/legacyapp"
	"seanime/internal/modules/system"
)

// webModules are the modules whose routes moved from internal/handlers (refactor step S-19 (b)).
// Their routes read the legacy app through an adapter (internal/host/legacyapp), and the request
// checks and profile hooks still in internal/handlers through its bridges, until those move too.
// The normal server and the mobile server both mount them.
type webModules struct {
	system *system.Module
}

// newWebModules builds the modules on app.
func newWebModules(app *core.App) *webModules {
	legacy := legacyapp.New(app)
	security := handlers.NewLegacySecurity(app)
	profileHooks := handlers.NewLegacyProfileHooks(app)
	return &webModules{
		system: system.New(system.Deps{
			App:          legacy,
			Security:     security,
			Profiles:     profileHooks,
			ClientEvents: (&handlers.Handler{App: app}).HandleClientEvents,
		}),
	}
}

// list returns the modules, in start order.
func (w *webModules) list() []Module {
	return []Module{w.system}
}

// routeSetup adds what the route setup takes from these modules (the event websocket, the
// status) to mods.
func (w *webModules) routeSetup(mods handlers.ModuleRoutes) handlers.ModuleRoutes {
	mods.Events = w.system.Events
	mods.Status = w.system.Status
	return mods
}
