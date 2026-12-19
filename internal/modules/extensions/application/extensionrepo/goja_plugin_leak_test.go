package extension_repo

import (
	"sync/atomic"
	"testing"
	"time"

	"seanime/internal/events"
	"seanime/internal/goja/goja_runtime"
	"seanime/internal/hook"
	"seanime/internal/testutil/leakcheck"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#271): loading and unloading a plugin must leave nothing running. Each load
// used to leave about 11 goroutines (19 counting ChromeDP's), and the plugin with them.

const leakTestReloads = 10

// pluginLeakEnv is what NewGojaPlugin needs, set up once so that the reloads below count only
// the plugin's own goroutines (InitTestPlugin opens a new database each time).
type pluginLeakEnv struct {
	logger  *zerolog.Logger
	manager *goja_runtime.Manager
	ws      events.WSEventManagerInterface
}

func newPluginLeakEnv(t *testing.T) pluginLeakEnv {
	t.Helper()
	opts := DefaultTestPluginOptions()
	opts.ID = "leak-env"
	opts.Payload = `function init() {}`
	p, logger, manager, _, ws, err := InitTestPlugin(t, opts)
	require.NoError(t, err)
	p.ClearInterrupt()
	return pluginLeakEnv{logger: logger, manager: manager, ws: ws}
}

func (e pluginLeakEnv) load(t *testing.T, id, payload string) (*GojaPlugin, error) {
	t.Helper()
	opts := DefaultTestPluginOptions()
	opts.ID = id
	opts.Payload = payload
	ext := newTestPluginExtension(opts)
	p, _, err := NewGojaPlugin(ext, ext.Language, e.logger, e.manager, e.ws, func(string) {})
	return p, err
}

// A plugin with a UI, a hook and a fetch: its normal unload must stop everything it started and
// let the plugin be freed. The goroutine that waits for the UI to crash never ended after a
// normal unload, and it kept the plugin (its VMs, store and hooks' closures) in memory.
func TestPluginUnloadLeavesNoGoroutinesBehind(t *testing.T) {
	env := newPluginLeakEnv(t)
	payload := `
function init() {
	$app.onGetAnime((e) => { e.next() })
	$ui.register((ctx) => {
		ctx.state(0)
	})
}`
	base := leakcheck.Baseline(t)

	var freed atomic.Int32
	for range leakTestReloads {
		p, err := env.load(t, "leak-unload-plugin", payload)
		require.NoError(t, err)
		p.ClearInterrupt()
		leakcheck.Track(p, &freed)
	}

	after := leakcheck.Goroutines(t, base+3)
	t.Logf("goroutines: %d before, %d after %d loads and unloads", base, after, leakTestReloads)
	leakcheck.Collected(t, &freed, leakTestReloads)
}

// A plugin whose UI crashes (too many exceptions) still unloads itself: its hooks are unbound and
// nothing it started keeps running.
func TestPluginUICrashUnloadsThePlugin(t *testing.T) {
	env := newPluginLeakEnv(t)
	payload := `
function init() {
	$app.onGetAnime((e) => { e.next() })
	$ui.register((ctx) => {
		for (let i = 0; i < 5; i++) {
			ctx.setTimeout(() => { throw new Error("boom") }, 1)
		}
	})
}`
	hooks := hook.GlobalHookManager.OnGetAnime().Length()
	base := leakcheck.Baseline(t)

	p, err := env.load(t, "leak-crash-plugin", payload)
	require.NoError(t, err)
	require.Equal(t, hooks+1, hook.GlobalHookManager.OnGetAnime().Length())

	require.Eventually(t, func() bool {
		return hook.GlobalHookManager.OnGetAnime().Length() == hooks
	}, leakcheck.Timeout, 10*time.Millisecond, "the crashed plugin's hook is unbound")
	require.True(t, p.interrupted.Load())
	p.ClearInterrupt() // the repository unloading it afterwards is harmless

	leakcheck.Goroutines(t, base+3)
}
