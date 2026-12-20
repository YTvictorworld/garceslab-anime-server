package handlers

import (
	"net/http"
	"seanime/internal/core"
	"seanime/internal/host/legacyapp"
	"seanime/internal/modules/catalog"
	"seanime/internal/modules/debrid"
	extensionswebapi "seanime/internal/modules/extensions/webapi"
	"seanime/internal/modules/library"
	"seanime/internal/modules/playback"
	profilesmodule "seanime/internal/modules/profiles"
	"seanime/internal/modules/releases"
	"seanime/internal/modules/security"
	securitywebapi "seanime/internal/modules/security/webapi"
	"seanime/internal/modules/settings"
	"seanime/internal/modules/system"

	"github.com/labstack/echo/v4"
)

// testWebModules builds the modules whose routes moved from internal/handlers into modules, as
// internal/host's newWebModules does (refactor step S-19 (b)): their /api/v1 routes, and what the
// route setup takes from them (the security checks, the event websocket, the status).
type testWebModules struct {
	hooks    *profilesmodule.Hooks
	security *security.Module
	system   *system.Module
	settings *settings.Module
	catalog  *catalog.Web
	library  *library.Web
	playback *playback.Web
	debrid   *debrid.Web
	releases *releases.Web
}

func newTestWebModules(app *core.App) *testWebModules {
	legacy := legacyapp.New(app)
	w := &testWebModules{}
	status := func(c echo.Context) any { return w.system.Status(c) }
	var mod *profilesmodule.Module
	if app.ProfilesParts != nil {
		mod, _ = app.ProfilesParts.Module.(*profilesmodule.Module)
	}
	hooks := profilesmodule.NewHooks(mod, legacy, status)
	w.hooks = hooks
	w.security = security.New(security.Deps{App: legacy, Status: status})
	w.system = system.New(system.Deps{
		App:          legacy,
		Security:     w.security.Guards(),
		Profiles:     hooks,
		ClientEvents: extensionswebapi.ClientEvents(app.WSEventManager),
	})
	w.settings = settings.New(settings.Deps{App: legacy, Security: w.security.Guards(), Profiles: hooks, Status: status})
	w.catalog = catalog.NewWeb(catalog.WebDeps{App: legacy})
	w.library = library.NewWeb(library.WebDeps{App: legacy, Security: w.security.Guards()})
	w.playback = playback.NewWeb(playback.WebDeps{App: legacy, Security: w.security.Guards(), Library: w.library, Catalog: w.catalog})
	w.debrid = debrid.NewWeb(debrid.WebDeps{App: legacy, Security: w.security.Guards()})
	w.releases = releases.NewWeb(releases.WebDeps{App: legacy, Profiles: hooks})
	return w
}

func (w *testWebModules) routes(v1 *echo.Group) {
	w.security.Routes(v1)
	w.system.Routes(v1)
	w.settings.Routes(v1)
	w.catalog.Routes(v1)
	w.library.Routes(v1)
	w.playback.Routes(v1)
	w.debrid.Routes(v1)
	w.releases.Routes(v1)
}

func (w *testWebModules) setup(mods ModuleRoutes) ModuleRoutes {
	mods.Security = w.security.Guards()
	mods.Events = w.system.Events
	return mods
}

// The client identity of the tests' signed clients and the checks internal/host passes to the
// modules, from the security module (they were internal/handlers' until refactor step S-19 (b)).
const (
	clientIdHeaderName      = securitywebapi.ClientIDHeader
	clientIdProofHeaderName = securitywebapi.ClientIDProofHeader
)

func testGuards(app *core.App) *security.Guards {
	return security.New(security.Deps{App: legacyapp.New(app)}).Guards()
}

func generateClientIdentityProof(app *core.App, clientID string) string {
	return testGuards(app).ClientIdentityProof(clientID)
}

func RequestClientID(c echo.Context) string       { return security.RequestClientID(c) }
func RequestClientPlatform(c echo.Context) string { return security.RequestClientPlatform(c) }
func RequestUsesTrustedHTTPS(r *http.Request) bool {
	return securitywebapi.RequestUsesTrustedHTTPS(r)
}
func MediaConsumptionGuard(app *core.App) func(c echo.Context) error {
	return testGuards(app).GuardMediaConsumption
}
func MediaConsumptionDenied(app *core.App) func(r *http.Request) error {
	return testGuards(app).MediaConsumptionDenied
}
func StrictFilesystemPathGuard(app *core.App) func(c echo.Context, path string) error {
	return testGuards(app).GuardStrictFilesystemPath
}
