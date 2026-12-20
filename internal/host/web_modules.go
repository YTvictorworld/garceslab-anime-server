package host

import (
	"seanime/internal/core"
	"seanime/internal/events"
	"seanime/internal/handlers"
	"seanime/internal/host/legacyapp"
	"seanime/internal/modules/catalog"
	"seanime/internal/modules/debrid"
	"seanime/internal/modules/library"
	"seanime/internal/modules/playback"
	"seanime/internal/modules/profiles"
	"seanime/internal/modules/releases"
	"seanime/internal/modules/security"
	"seanime/internal/modules/settings"
	"seanime/internal/modules/system"

	"github.com/labstack/echo/v4"
)

// webModules are the routes that moved from internal/handlers into modules (refactor step
// S-19 (b)): the new modules made of them (security, system, settings) and the web routes of
// existing modules (catalog, library, playback, debrid, releases), which the mobile server mounts too although it doesn't build
// those modules. Their routes read the legacy app through an adapter (internal/host/legacyapp)
// and use each other through ports: the security module's checks, the profiles module's hooks,
// the system module's status.
type webModules struct {
	// profileHooks are the profiles module's hooks the other modules' routes call (they do
	// nothing on a server without profiles).
	profileHooks *profiles.Hooks
	security     *security.Module
	system       *system.Module
	settings     *settings.Module
	// The web routes of existing modules.
	catalog  *catalog.Web
	library  *library.Web
	playback *playback.Web
	debrid   *debrid.Web
	releases *releases.Web
}

// newWebModules builds them on app.
func newWebModules(app *core.App) *webModules {
	legacy := legacyapp.New(app)
	w := &webModules{}
	// The status, which the login and the settings saves answer with, is the system module's
	// (built below; the modules call it only when they answer a request).
	status := func(c echo.Context) any { return w.system.Status(c) }
	w.profileHooks = profiles.NewHooks(profilesModuleOf(app), legacy, status)
	// The security module's checks are one value for the whole server: its failed-login and
	// websocket limits count the requests of every route.
	w.security = security.New(security.Deps{App: legacy, Status: status})
	guards := w.security.Guards()
	// The events the clients send over the websocket go to the extensions module (the plugins'
	// UI and the web views listen to them).
	var clientEvents func(event *events.WebsocketClientEvent)
	if m := extensionsModuleOf(app); m != nil {
		clientEvents = m.ClientEvents()
	}
	w.system = system.New(system.Deps{
		App:          legacy,
		Security:     guards,
		Profiles:     w.profileHooks,
		ClientEvents: clientEvents,
	})
	w.settings = settings.New(settings.Deps{App: legacy, Security: guards, Profiles: w.profileHooks, Status: status})
	w.catalog = catalog.NewWeb(catalog.WebDeps{App: legacy})
	w.library = library.NewWeb(library.WebDeps{App: legacy, Security: guards})
	w.playback = playback.NewWeb(playback.WebDeps{App: legacy, Security: guards, Library: w.library, Catalog: w.catalog})
	w.debrid = debrid.NewWeb(debrid.WebDeps{App: legacy, Security: guards})
	w.releases = releases.NewWeb(releases.WebDeps{App: legacy, Profiles: w.profileHooks})
	return w
}

// guards is the security module's checks, which the other modules' routes get as their ports.
func (w *webModules) guards() *security.Guards { return w.security.Guards() }

// list returns the new modules, in start order (host starts and stops them with the others).
func (w *webModules) list() []Module {
	return []Module{w.security, w.system, w.settings}
}

// webRoutes adds the web routes of the existing modules to the /api/v1 group.
func (w *webModules) webRoutes(v1 *echo.Group) {
	w.catalog.Routes(v1)
	w.library.Routes(v1)
	w.playback.Routes(v1)
	w.debrid.Routes(v1)
	w.releases.Routes(v1)
}

// routeSetup adds what the route setup takes from these modules (the security checks and
// server-wide middleware, the event websocket) to mods.
func (w *webModules) routeSetup(mods handlers.ModuleRoutes) handlers.ModuleRoutes {
	mods.Security = w.guards()
	mods.Events = w.system.Events
	return mods
}
