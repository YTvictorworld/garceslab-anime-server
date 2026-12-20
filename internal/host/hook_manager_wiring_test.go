package host

import (
	"seanime/internal/core"
	"testing"

	"github.com/stretchr/testify/require"
)

// Verifies the hook manager's wiring (refactor step S-18b (d)): the extensions module creates it,
// and core keeps and passes on that one.
func TestHookManagerIsTheExtensionsModules(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)

	app := core.NewApp(appConfigOptions(core.SeanimeFlags{DataDir: dataDir}, nil), nil)
	t.Cleanup(app.Cleanup)

	m := extensionsModuleOf(app)
	require.NotNil(t, m)
	require.NotNil(t, m.HookManager())
	require.True(t, m.HookManager() == app.HookManager, "core must keep the module's hook manager")
	require.True(t, app.ExtensionsParts().HookManager == app.HookManager)
}
