package extension_repo

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"seanime/internal/modules/extensions/application/plugin"
	"testing"
	"time"

	"seanime/internal/events"
	"seanime/internal/hook"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	goja_runtime "seanime/internal/modules/extensions/application/gojaruntime"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/util"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#154): a hook runs on a runtime borrowed from the plugin's pool. A callback
// registered from that runtime ($store.watch, $storage.watch, ...) must not run on it while the
// hook still uses it. Before the fix the callback ran on the plugin UI scheduler goroutine, at the
// same time as the hook (a data race on the goja runtime, and "overlap" was true).
//
// The hook registers the callback, triggers it, then keeps using its runtime for a while. The
// callback records whether the hook was still running when it ran.
func poolOwnerHookPayload(watch string) string {
	return fmt.Sprintf(`
	function init() {
		$app.onGetAnime((e) => {
			globalThis.hookRunning = true
			%s

			// keep using this runtime; stop early only if the callback already ran
			const start = Date.now()
			let n = 0
			while (Date.now() - start < 150 && globalThis.callbackRan !== true) {
				n = (n + 1) %% 1000
			}
			globalThis.hookRunning = false
			e.next()
		})
	}
	`, watch)
}

func runPoolOwnerHookTest(t *testing.T, opts TestPluginOptions) {
	t.Helper()

	// A hook manager of our own: the AniList fixture env that SetupHooks needs isn't available
	// everywhere (CI), and the hook is triggered directly below.
	opts.SetupHooks = false
	hook.SetGlobalHookManager(hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()}))

	p, _, _, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)
	t.Cleanup(p.ClearInterrupt)

	err = hook.GlobalHookManager.OnGetAnime().Trigger(&platform.GetAnimeEvent{Anime: &anilist.BaseAnime{ID: 1}})
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		return p.store.Get("overlap") != nil
	}, 5*time.Second, 5*time.Millisecond, "the callback never ran")
	require.Equal(t, false, p.store.Get("overlap"), "the callback ran while the hook was using its runtime")
}

func TestGojaPluginStoreWatchCallbackWaitsForTheHookOnItsRuntime(t *testing.T) {
	opts := DefaultTestPluginOptions()
	opts.Payload = poolOwnerHookPayload(`
			$store.watch("trigger", (v) => {
				$store.set("overlap", globalThis.hookRunning === true)
				globalThis.callbackRan = true
			})
			$store.set("trigger", 1)`)

	runPoolOwnerHookTest(t, opts)
}

func TestGojaPluginStorageWatchCallbackWaitsForTheHookOnItsRuntime(t *testing.T) {
	opts := DefaultTestPluginOptions()
	opts.ID = "pool-owner-storage"
	opts.Permissions = extension.PluginPermissions{
		Scopes: []extension.PluginPermissionScope{extension.PluginPermissionStorage},
	}
	opts.Payload = poolOwnerHookPayload(`
			$storage.watch("trigger", (v) => {
				$store.set("overlap", globalThis.hookRunning === true)
				globalThis.callbackRan = true
			})
			$storage.set("trigger", 1)`)

	runPoolOwnerHookTest(t, opts)
}

// The hook owns its runtime while it runs, so $await must hand the runtime over while it waits:
// the fetch promise is settled on that runtime by another goroutine. Hooks that $await a fetch,
// and async hooks that call e.next() after an await, still work.
func TestGojaPluginHookAwaitAndAsyncHooksStillWork(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"value": "data"}`)
	}))
	t.Cleanup(server.Close)

	opts := DefaultTestPluginOptions()
	opts.ID = "pool-owner-await"
	opts.SetupHooks = false
	opts.Permissions = extension.PluginPermissions{
		Allow: extension.PluginAllowlist{
			NetworkAccess: extension.PluginNetworkAcess{AllowedDomains: []string{"*"}, Reasoning: "test server"},
		},
	}
	opts.Payload = fmt.Sprintf(`
	function init() {
		$app.onGetAnime((e) => {
			const res = $await(fetch("%s"))
			$store.set("awaited", res.json().value)
			e.next()
		})
		$app.onGetAnime(async (e) => {
			const res = await fetch("%s")
			$store.set("async", res.json().value)
			e.next()
		})
		$app.onGetAnime((e) => {
			$store.set("last", e.anime.id)
			e.next()
		})
	}
	`, server.URL, server.URL)

	hook.SetGlobalHookManager(hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()}))
	p, _, _, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)
	t.Cleanup(p.ClearInterrupt)

	err = hook.GlobalHookManager.OnGetAnime().Trigger(&platform.GetAnimeEvent{Anime: &anilist.BaseAnime{ID: 7}})
	require.NoError(t, err)
	require.Equal(t, "data", p.store.Get("awaited"))

	require.Eventually(t, func() bool {
		return p.store.Get("async") != nil && p.store.Get("last") != nil
	}, 5*time.Second, 5*time.Millisecond, "the async hook or the hook after it never finished")
	require.Equal(t, "data", p.store.Get("async"))
	require.EqualValues(t, 7, p.store.Get("last"))
}

// The same for an extension provider runtime: callClassMethod owns it through its RuntimeLock, so
// a $store.watch callback registered by the provider waits for the call to finish. Before, it ran
// on the provider's scheduler goroutine during the call.
func TestGojaProviderStoreWatchCallbackWaitsForTheCallOnItsRuntime(t *testing.T) {
	logger := util.NewLogger()
	ext := &extension.Extension{
		ID:       "pool-owner-provider",
		Name:     "pool owner provider",
		Version:  "0.1.0",
		Language: extension.LanguageJavascript,
		Type:     extension.TypeAnimeTorrentProvider,
		Payload: `
class Provider {
  search() {
    globalThis.callRunning = true
    $store.watch("trigger", (v) => {
      $store.set("overlap", globalThis.callRunning === true)
      globalThis.callbackRan = true
    })
    $store.set("trigger", 1)
    const start = Date.now()
    let n = 0
    while (Date.now() - start < 150 && globalThis.callbackRan !== true) {
      n = (n + 1) % 1000
    }
    globalThis.callRunning = false
    return []
  }
  smartSearch() { return [] }
  getTorrentInfoHash(torrent) { return "" }
  getTorrentMagnetLink() { return "" }
  getLatest() { return [] }
  getSettings() { return { canSmartSearch: false, smartSearchFilters: [], supportsAdult: false, type: "main" } }
}
`,
	}

	_, provider, err := NewGojaAnimeTorrentProvider(ext, ext.Language, logger, goja_runtime.NewManager(logger), events.NewMockWSEventManager(logger), plugin.NewAppContext())
	require.NoError(t, err)
	t.Cleanup(provider.ClearInterrupt)

	_, err = provider.callClassMethod(context.Background(), "search")
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		return provider.store.Get("overlap") != nil
	}, 5*time.Second, 5*time.Millisecond, "the callback never ran")
	require.Equal(t, false, provider.store.Get("overlap"), "the callback ran during the provider call")
}

// The plugin UI runtime is owned by its scheduler. The global fetch settled its promises from its
// own goroutine (under RuntimeLock, which the scheduler doesn't take), so a .then callback ran at
// the same time as the UI code. Now it runs as a scheduler job, after the current one.
func TestGojaPluginUIGlobalFetchCallbackWaitsForTheUIJob(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"value": "data"}`)
	}))
	t.Cleanup(server.Close)

	opts := DefaultTestPluginOptions()
	opts.ID = "pool-owner-ui-fetch"
	opts.SetupHooks = false
	opts.Permissions = extension.PluginPermissions{
		Allow: extension.PluginAllowlist{
			NetworkAccess: extension.PluginNetworkAcess{AllowedDomains: []string{"*"}, Reasoning: "test server"},
		},
	}
	opts.Payload = fmt.Sprintf(`
	function init() {
		$ui.register((ctx) => {
			globalThis.uiRunning = true
			fetch("%s").then((res) => {
				$store.set("value", res.json().value)
				$store.set("overlap", globalThis.uiRunning === true)
				globalThis.callbackRan = true
			})
			const start = Date.now()
			let n = 0
			while (Date.now() - start < 150 && globalThis.callbackRan !== true) {
				n = (n + 1) %% 1000
			}
			globalThis.uiRunning = false
		})
	}
	`, server.URL)

	p, _, _, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)
	t.Cleanup(p.ClearInterrupt)

	require.Eventually(t, func() bool {
		return p.store.Get("overlap") != nil
	}, 5*time.Second, 5*time.Millisecond, "the fetch callback never ran")
	require.Equal(t, "data", p.store.Get("value"))
	require.Equal(t, false, p.store.Get("overlap"), "the fetch callback ran during the UI job")
}
