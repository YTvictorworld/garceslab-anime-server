package host

import (
	"seanime/internal/core"
	extension "seanime/internal/modules/extensions/contracts"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Verifies the extension bank's wiring (refactor step S-18b (c)): the bank core shares with the
// legacy code is the extensions module's, its notices go through the server's event bus (the one
// the module set gets and closes), and a subscriber's channels close when the module set stops.
func TestExtensionBankNoticesGoThroughTheServerBus(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)

	app := core.NewApp(appConfigOptions(core.SeanimeFlags{DataDir: dataDir}, nil), nil)
	t.Cleanup(app.Cleanup)
	require.NotNil(t, app.EventBus())

	m := extensionsModuleOf(app)
	require.NotNil(t, m)
	require.Same(t, m.ExtensionBankRef(), app.ExtensionBankRef, "core must share the module's bank")
	require.Same(t, app.ExtensionBankRef, app.ExtensionsParts().ExtensionBankRef)

	set := newModuleSet(app)
	require.Same(t, app.EventBus(), set.bus, "the modules must get the bus the bank uses")

	sub := app.ExtensionBankRef.Get().Subscribe("host-test", extension.NoticeCustomSourcesChanged)
	app.ExtensionBankRef.Get().Set("host-test-source", extension.NewPluginExtension(&extension.Extension{ID: "host-test-source", Type: extension.TypeCustomSource}))
	select {
	case ev := <-sub.OnCustomSourcesChanged():
		require.Equal(t, "host-test-source", ev.ID)
	case <-time.After(5 * time.Second):
		t.Fatal("no notice for a custom source added to the app's bank")
	}

	require.NoError(t, set.stop())
	select {
	case _, ok := <-sub.OnCustomSourcesChanged():
		require.False(t, ok, "the subscriber's channel must close with the bus")
	case <-time.After(5 * time.Second):
		t.Fatal("the subscriber's channel stayed open after the module set stopped")
	}
}
