package extension_repo

import (
	"context"
	"fmt"
	"seanime/internal/modules/extensions/application/plugin"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	goja_runtime "seanime/internal/modules/extensions/application/gojaruntime"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/modules/extensions/contracts/hook"
	"seanime/internal/testutil/leakcheck"

	"github.com/dop251/goja"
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
	// appContext is the plugin app context of the env's first plugin, which the others share.
	appContext plugin.AppContext
}

func newPluginLeakEnv(t *testing.T) pluginLeakEnv {
	t.Helper()
	opts := DefaultTestPluginOptions()
	opts.ID = "leak-env"
	opts.Payload = `function init() {}`
	p, logger, manager, _, ws, err := InitTestPlugin(t, opts)
	require.NoError(t, err)
	p.ClearInterrupt()
	return pluginLeakEnv{logger: logger, manager: manager, ws: ws, appContext: p.appContext}
}

// hooks is the hook manager the env's plugins bind their hooks to (their app context's).
func (e pluginLeakEnv) hooks() hook.Manager { return e.appContext.HookManager() }

func (e pluginLeakEnv) load(t *testing.T, id, payload string) (*GojaPlugin, error) {
	t.Helper()
	opts := DefaultTestPluginOptions()
	opts.ID = id
	opts.Payload = payload
	ext := newTestPluginExtension(opts)
	p, _, err := NewGojaPlugin(ext, ext.Language, e.logger, e.manager, e.ws, e.appContext, func(string) {})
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
	hooks := env.hooks().OnGetAnime().Length()
	base := leakcheck.Baseline(t)

	p, err := env.load(t, "leak-crash-plugin", payload)
	require.NoError(t, err)
	require.Equal(t, hooks+1, env.hooks().OnGetAnime().Length())

	require.Eventually(t, func() bool {
		return env.hooks().OnGetAnime().Length() == hooks
	}, leakcheck.Timeout, 10*time.Millisecond, "the crashed plugin's hook is unbound")
	require.True(t, p.interrupted.Load())
	p.ClearInterrupt() // the repository unloading it afterwards is harmless

	leakcheck.Goroutines(t, base+3)
}

// A plugin whose code or init fails must not keep what it set up before failing: its UI and
// scheduler, its timers, its hook VM pool, and the hooks its init registered (they kept running
// on every event, and the next load of the same plugin reused the dead plugin's pool).
func TestFailedPluginLoadCleansUp(t *testing.T) {
	env := newPluginLeakEnv(t)
	cases := []struct {
		name     string
		language extension.Language
		payload  string
	}{
		{"init throws", extension.LanguageJavascript, `
function init() {
	$app.onGetAnime((e) => { e.next() })
	$ui.register((ctx) => {
		ctx.setInterval(() => {}, 60000)
		$store.watch("key", () => {})
	})
	throw new Error("init failed")
}`},
		{"code throws", extension.LanguageJavascript, `
$app.onGetAnime((e) => { e.next() })
throw new Error("code failed")
function init() {}`},
		{"syntax error", extension.LanguageJavascript, `function init() {`},
		{"typescript error", extension.LanguageTypescript, `function init( {`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := "leak-failed-plugin"
			hooks := env.hooks().OnGetAnime().Length()
			base := leakcheck.Baseline(t)

			for range leakTestReloads {
				opts := DefaultTestPluginOptions()
				opts.ID = id
				opts.Payload = tc.payload
				opts.Language = tc.language
				ext := newTestPluginExtension(opts)
				_, _, err := NewGojaPlugin(ext, ext.Language, env.logger, env.manager, env.ws, env.appContext, func(string) {})
				require.Error(t, err)
			}

			after := leakcheck.Goroutines(t, base+3)
			t.Logf("goroutines: %d before, %d after %d failed loads", base, after, leakTestReloads)
			require.Equal(t, hooks, env.hooks().OnGetAnime().Length(), "the failed plugin's hooks are unbound")
			runErr := env.manager.Run(context.Background(), id, func(*goja.Runtime) error { return nil })
			require.Error(t, runErr, "the failed plugin's VM pool is deleted")
		})
	}
}

// A UI that crashes unloads the plugin from another goroutine, possibly while init is still
// running and registering hooks. Unbinding the hooks there raced with init adding to the same
// list (go test -race), and a hook added during the unload could stay bound. The race detector
// sees the race only when the crash lands between two registrations, so the test crashes a few
// plugins.
func TestPluginUICrashDuringInitUnbindsEveryHook(t *testing.T) {
	env := newPluginLeakEnv(t)
	payload := `
function init() {
	$ui.register((ctx) => {
		for (let i = 0; i < 5; i++) {
			ctx.setTimeout(() => { throw new Error("boom") }, 1)
		}
	})
	// Keep registering hooks while the crash unloads the plugin on the other goroutine.
	const start = Date.now()
	while (Date.now() - start < 100) {
		$app.onGetAnime((e) => { e.next() })
	}
}`
	hooks := env.hooks().OnGetAnime().Length()
	base := leakcheck.Baseline(t)

	for range 8 {
		p, err := env.load(t, "leak-ui-crash-init-plugin", payload)
		require.NoError(t, err)
		require.Eventually(t, p.interrupted.Load, leakcheck.Timeout, 10*time.Millisecond, "the crashed UI unloads the plugin")
		p.ClearInterrupt()

		require.Eventually(t, func() bool {
			return env.hooks().OnGetAnime().Length() == hooks
		}, leakcheck.Timeout, 10*time.Millisecond, "no hook of the unloaded plugin stays bound")
	}
	leakcheck.Goroutines(t, base+3)
}

// Hooks that run at the same time make the plugin's VM pool create runtimes on their goroutines,
// and each one bound its storage into the plugin, at the same time as the other hooks and as an
// unload reading it (go test -race).
func TestPluginUnloadWhileHooksCreateRuntimesDoesNotRace(t *testing.T) {
	env := newPluginLeakEnv(t)
	opts := DefaultTestPluginOptions()
	opts.ID = "leak-storage-plugin"
	opts.Permissions = extension.PluginPermissions{Scopes: []extension.PluginPermissionScope{extension.PluginPermissionStorage}}
	opts.Payload = `
function init() {
	$app.onGetAnime((e) => {
		const start = Date.now()
		while (Date.now() - start < 50) {}
		e.next()
	})
}`
	ext := newTestPluginExtension(opts)
	base := leakcheck.Baseline(t)

	p, _, err := NewGojaPlugin(ext, ext.Language, env.logger, env.manager, env.ws, env.appContext, func(string) {})
	require.NoError(t, err)

	// More hooks at once than the pool has runtimes, so it creates new ones.
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			title := "Leak test"
			_ = env.hooks().OnGetAnime().Trigger(&platform.GetAnimeEvent{
				Anime: &anilist.BaseAnime{ID: 1, Title: &anilist.BaseAnime_Title{English: &title}},
			})
		})
	}
	time.Sleep(25 * time.Millisecond) // no synchronisation with the hooks on purpose
	p.ClearInterrupt()
	wg.Wait()

	leakcheck.Goroutines(t, base+3)
}

// #314: ctx.setInterval no longer starts a goroutine per interval: a plugin with many intervals
// runs as many goroutines as one with a single interval (each interval had a goroutine that woke
// up every period), and unloading it leaves nothing running.
func TestPluginIntervalsUseNoGoroutineEach(t *testing.T) {
	env := newPluginLeakEnv(t)
	payload := func(intervals int) string {
		return fmt.Sprintf(`
function init() {
	$ui.register((ctx) => {
		for (let i = 0; i < %d; i++) {
			ctx.setInterval(() => {}, 60000)
		}
		$store.set("registered", true)
	})
}`, intervals)
	}
	base := leakcheck.Baseline(t)

	running := func(id string, intervals int) int {
		p, err := env.load(t, id, payload(intervals))
		require.NoError(t, err)
		require.Eventually(t, func() bool { return p.store.Get("registered") == true },
			leakcheck.Timeout, 5*time.Millisecond, "the UI registered its intervals")
		n := leakcheck.Baseline(t)
		p.ClearInterrupt()
		leakcheck.Goroutines(t, base+3)
		return n
	}

	one := running("interval-one-plugin", 1)
	many := running("interval-many-plugin", 50)
	t.Logf("goroutines: %d before, %d with 1 interval, %d with 50", base, one, many)
	require.Less(t, many-one, 5, "each interval runs a goroutine")
}
