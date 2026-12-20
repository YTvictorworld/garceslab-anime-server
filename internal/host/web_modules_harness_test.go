package host

import (
	"net/http"
	"seanime/internal/core"
	"seanime/internal/host/legacyapp"
	"seanime/internal/modules/security"
	securitywebapi "seanime/internal/modules/security/webapi"

	"github.com/labstack/echo/v4"
)

// The harness of the route tests that were internal/handlers' (refactor step S-19 (b) moved them
// here with the route setup): a test server built by hand (profilesTestEnv.mount) mounts the
// modules whose routes moved out of internal/handlers exactly as the server does (newWebModules),
// plus the modules the test chooses.

// testWebModules are newWebModules' modules, with the two calls the harness uses.
type testWebModules struct{ *webModules }

func newTestWebModules(app *core.App) *testWebModules {
	return &testWebModules{webModules: newWebModules(app)}
}

// routes adds their /api/v1 routes.
func (w *testWebModules) routes(v1 *echo.Group) {
	for _, m := range w.list() {
		m.Routes(v1)
	}
	w.webRoutes(v1)
}

// setup adds what the route setup takes from them to mods.
func (w *testWebModules) setup(mods routeModules) routeModules { return w.routeSetup(mods) }

// The client identity of the tests' signed clients and the checks host passes to the modules,
// from the security module (they were internal/handlers' until refactor step S-19 (b)).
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
