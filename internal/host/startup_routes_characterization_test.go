package host

import (
	"embed"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"seanime/internal/core"
	"seanime/internal/handlers"

	"github.com/stretchr/testify/require"
)

// Characterization test of the startup (refactor step S-19, PLAN §8.6): the routes the normal
// server mounts, as startAppLoop builds them (core.NewApp with run.go's options, the Echo app,
// the modules and the legacy route setup). S-19 empties internal/handlers and core.App into
// modules; the list of routes (method and path) must not change while it does. When a route is
// added or removed on purpose, rewrite the golden file:
//
//	go test ./internal/host -run TestCharacterizationStartupRoutes -update-golden
//
// The handler names are not part of the list: a handler that moves into a module keeps its route.
func TestCharacterizationStartupRoutes(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)

	app := core.NewApp(appConfigOptions(core.SeanimeFlags{DataDir: dataDir}, nil), nil)
	t.Cleanup(app.Cleanup)

	e := core.NewEchoApp(app, &embed.FS{})
	set := newModuleSet(app)
	t.Cleanup(func() { _ = set.stop() })
	handlers.InitRoutesWithModules(app, e, set.routeSetup())

	var routes []string
	for _, r := range e.Routes() {
		routes = append(routes, r.Method+" "+r.Path)
	}
	checkGolden(t, filepath.Join("testdata", "startup_routes.golden"), routeList(t, routes))
}

// routeList sorts the routes and drops duplicates (Echo lists a route once per registration).
func routeList(t *testing.T, routes []string) []byte {
	t.Helper()
	sort.Strings(routes)
	routes = compactStrings(routes)
	require.NotEmpty(t, routes)
	return []byte(strings.Join(routes, "\n") + "\n")
}
