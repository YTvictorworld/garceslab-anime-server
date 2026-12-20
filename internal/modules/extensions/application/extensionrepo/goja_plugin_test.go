package extension_repo

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"seanime/internal/catalog/anilist_platform"
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/catalog/anilistcache"
	"seanime/internal/catalog/fillermanager"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/database/db"
	"seanime/internal/database/db_bridge"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	extbank "seanime/internal/modules/extensions/application/bank"
	goja_runtime "seanime/internal/modules/extensions/application/gojaruntime"
	"seanime/internal/modules/extensions/application/plugin"
	plugin_ui "seanime/internal/modules/extensions/application/plugin/ui"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/modules/extensions/contracts/hook"
	"seanime/internal/modules/extensions/infrastructure/sqlite"
	"seanime/internal/releases/localfile"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"seanime/internal/util/filecache"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

type pluginTestPaths struct {
	DocumentsDir  string
	CollectionDir string
}

func newPluginTestPaths(t testing.TB) pluginTestPaths {
	t.Helper()

	env := testutil.NewTestEnv(t)
	documentsDir := env.MustMkdir("Documents")
	collectionDir := env.MustMkdir("Documents", "collection")
	env.MustWriteFixtureFile("/Documents/collection/fixture.txt", []byte("fixture"))

	return pluginTestPaths{
		DocumentsDir:  documentsDir,
		CollectionDir: collectionDir,
	}
}

// TestPluginOptions contains options for initializing a test plugin
type TestPluginOptions struct {
	ID          string
	Payload     string
	Language    extension.Language
	Permissions extension.PluginPermissions
	PoolSize    int
	Development bool
	// Database is the database the plugin uses; nil means a new empty one.
	Database *db.Database
	// Modules are given to the plugin's app context before the test's own (database, AniList
	// platform, websocket events, library paths).
	Modules plugin.AppContextModules
}

// DefaultTestPluginOptions returns default options for a test plugin
func DefaultTestPluginOptions() TestPluginOptions {
	return TestPluginOptions{
		ID:          "dummy-plugin",
		Payload:     "",
		Language:    extension.LanguageJavascript,
		Permissions: extension.PluginPermissions{},
		PoolSize:    15,
	}
}

// newTestPluginExtension returns the extension of a test plugin with the given options.
func newTestPluginExtension(opts TestPluginOptions) *extension.Extension {
	ext := &extension.Extension{
		ID:            opts.ID,
		Payload:       opts.Payload,
		Language:      opts.Language,
		Plugin:        &extension.PluginManifest{},
		IsDevelopment: opts.Development,
	}

	if len(opts.Permissions.Scopes) > 0 {
		ext.Plugin = &extension.PluginManifest{
			Permissions: opts.Permissions,
		}
	}

	ext.Plugin.Permissions.Allow = opts.Permissions.Allow
	return ext
}

// InitTestPlugin initializes a test plugin with the given options
func InitTestPlugin(t testing.TB, opts TestPluginOptions) (*GojaPlugin, *zerolog.Logger, *goja_runtime.Manager, *anilist_platform.AnilistPlatform, events.WSEventManagerInterface, error) {
	env := testutil.NewTestEnv(t)

	ext := newTestPluginExtension(opts)

	logger := util.NewLogger()
	database := opts.Database
	if database == nil {
		database = env.MustNewDatabase(logger)
	}
	wsEventManager := events.NewMockWSEventManager(logger)
	anilistClientRef := util.NewRef[anilist.AnilistClient](newPluginTestAnilistClient())
	extensionBankRef := util.NewRef[extension.UnifiedBank](extbank.NewStandalone())
	// Garceslab Anime (S-18b (e)): the plugin and the AniList platform share the test's own hook
	// manager (there is no package-level one), so the platform's hooks reach the plugin.
	hm := hook.NewHookManager(hook.NewHookManagerOptions{Logger: logger})
	anilistPlatform := anilist_platform.NewAnilistPlatformWithHooks(hm, anilistcache.NewHealth(), anilistClientRef, extensionBankRef, logger, database).(*anilist_platform.AnilistPlatform)
	// The platform treats the fixture client as a logged-in user; the test client wraps
	// it, so set a user the same way.
	anilistPlatform.SetUsername("plugin-test")
	anilistPlatformRef := util.NewRef[platform.Platform](anilistPlatform)

	manager := goja_runtime.NewManager(logger)

	appContext := plugin.NewAppContext()
	appContext.SetHookManager(hm)
	appContext.SetPluginDataStore(sqlite.PluginDataStore{})
	appContext.SetModulesPartial(opts.Modules)
	appContext.SetModulesPartial(plugin.AppContextModules{
		Database:           database,
		AnilistPlatformRef: anilistPlatformRef,
		WSEventManager:     wsEventManager,
		AnimeLibraryPaths:  &[]string{},
	})

	p, _, err := NewGojaPlugin(ext, opts.Language, logger, manager, wsEventManager, appContext, func(_ string) {})
	return p, logger, manager, anilistPlatform, wsEventManager, err
}

/////////////////////////////////////////////////////////////////////////////////////////////

func TestGojaPluginAnime(t *testing.T) {
	payload := `
	function init() {

		$ui.register(async (ctx) => {
			try {
				console.log("Fetching anime entry");
				ctx.anime.getAnimeMetadata("anilist", 21).then((metadata) => {
					console.log("Metadata", metadata)
					$store.set("metadataTitle", metadata.titles["en"])
				}).catch((e) => {
					console.error("Error fetching metadata", e)
				})
			} catch (e) {
				console.error("Error fetching metadata", e)
			}
			try {
				ctx.anime.getAnimeEntry(21).then((anime) => {
					console.log("Anime", anime)
					$store.set("entryMediaId", anime.mediaId)
				}).catch((e) => {
					console.error("Error fetching anime entry", e)
				})
			} catch (e) {
				console.error("Error fetching anime entry", e)
			}
		})
	}
	`
	opts := DefaultTestPluginOptions()
	opts.Payload = payload
	opts.Permissions = extension.PluginPermissions{
		Scopes: []extension.PluginPermissionScope{
			extension.PluginPermissionAnilist,
			extension.PluginPermissionDatabase,
		},
	}
	env := testutil.NewTestEnv(t)
	logger := util.NewLogger()
	database := env.MustNewDatabase(logger)
	// getAnimeEntry reads the library's local files; an empty library has an empty list.
	_, err := db_bridge.InsertLocalFiles(database, []*localfile.LocalFile{})
	require.NoError(t, err)
	opts.Database = database

	metadataProvider := &pluginTestMetadataProvider{Provider: metadata_provider.NewProvider(&metadata_provider.NewProviderImplOptions{
		Logger:           logger,
		FileCacher:       lo.Must(filecache.NewCacher(t.TempDir())),
		Database:         database,
		ExtensionBankRef: util.NewRef[extension.UnifiedBank](extbank.NewStandalone()),
	})}
	metadataProviderRef := util.NewRef[metadata_provider.Provider](metadataProvider)

	fillerManager := fillermanager.New(&fillermanager.NewFillerManagerOptions{
		Logger: logger,
		DB:     database,
	})

	opts.Modules = plugin.AppContextModules{
		Database:            database,
		MetadataProviderRef: metadataProviderRef,
		FillerManager:       fillerManager,
	}

	plugin, _, manager, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	manager.PrintPluginPoolMetrics(opts.ID)

	require.Eventually(t, func() bool {
		return plugin.store.Get("metadataTitle") != nil && plugin.store.Get("entryMediaId") != nil
	}, 5*time.Second, 20*time.Millisecond)
	require.Equal(t, "One Piece", plugin.store.Get("metadataTitle"))
	require.EqualValues(t, 21, plugin.store.Get("entryMediaId"))
}

/////////////////////////////////////////////////////////////////////////////////////////////

// Test that the plugin cannot access paths that are not allowed
// $os.readDir should throw an error
func TestGojaPluginPathNotAllowed(t *testing.T) {
	paths := newPluginTestPaths(t)
	homeDir, err := os.UserHomeDir()
	require.NoError(t, err)

	payload := fmt.Sprintf(`
function init() {
	$ui.register((ctx) => {
		const dirPath = %q;
		$os.readDir(dirPath);
	});
}
	`, homeDir)

	opts := DefaultTestPluginOptions()
	opts.Payload = payload
	opts.Permissions = extension.PluginPermissions{
		Scopes: []extension.PluginPermissionScope{
			extension.PluginPermissionSystem,
		},
		Allow: extension.PluginAllowlist{
			ReadPaths:  []string{paths.DocumentsDir},
			WritePaths: []string{"$TEMP/*"},
		},
	}

	_, _, manager, _, _, err := InitTestPlugin(t, opts)
	require.Error(t, err)

	manager.PrintPluginPoolMetrics(opts.ID)

}

/////////////////////////////////////////////////////////////////////////////////////////////

// Tests that we can register hooks and the UI handler.
// Tests that the state updates correctly and effects run as expected.
// Tests that we can fetch data from an external source.
func TestGojaPluginUIAndHooks(t *testing.T) {
	// Create a test server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		time.Sleep(2000 * time.Millisecond)
		fmt.Fprint(w, `{"test": "data"}`)
	}))
	defer server.Close()

	// Stands in for a public JSON API, so the test doesn't need the network.
	todos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id": %q, "title": "todo"}`, strings.TrimPrefix(r.URL.Path, "/todos/"))
	}))
	defer todos.Close()

	payload := fmt.Sprintf(`
	function init() {

		$app.onGetAnime(async (e) => {
			const url = "%s"

			// const res = $await(fetch(url))
			const res = await fetch(url)
			const data = res.json()
			console.log("fetched results in hook", data)
			$store.set("data", data)

			console.log("first hook fired");

			e.next();
		});

		$app.onGetAnime(async (e) => {
			console.log("results from first hook", $store.get("data"));

			e.next();
		});

		$ui.register((ctx) => {
			const url = "%s"
			const todosUrl = "%s/todos"
			console.log("this is the start");

			const count = ctx.state(0)

			ctx.effect(async () => {
				console.log("running effect that takes 1s")
				ctx.setTimeout(() => {
					console.log("1s elapsed since first effect called")
				}, 1000)
				let results
				try {
					results = await Promise.all([
					ctx.fetch(todosUrl + "/1"),
					ctx.fetch(todosUrl + "/2"),
					ctx.fetch(todosUrl + "/3"),
					ctx.fetch(todosUrl + "/3"),
					ctx.fetch(todosUrl + "/3"),
					ctx.fetch(url),
					])
				} catch (err) {
					$store.set("uiFetchError", String(err))
					return
				}
				const [a, b, c, d, e, f] = results
				console.log("fetch results", a.json(), b.json(), c.json(), d.json(), e.json(), f.json())
				$store.set("todo1", a.json().id)
				$store.set("uiFetch", f.json().test)
			}, [count])

			ctx.effect(() => {
				console.log("running effect that runs fast ran second")
			}, [count])

			count.set(p => p+1)

			console.log("this is the end");
		});

	}
	`, server.URL, server.URL, todos.URL)

	opts := DefaultTestPluginOptions()
	opts.Payload = payload
	// ctx.fetch only reaches allowed domains; both test servers listen on 127.0.0.1.
	opts.Permissions.Allow.NetworkAccess = extension.PluginNetworkAcess{AllowedDomains: []string{"127.0.0.1"}}

	plugin, _, manager, anilistPlatform, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	getAnimeDone := make(chan error, 1)
	go func() {
		time.Sleep(time.Second)
		_, err := anilistPlatform.GetAnime(t.Context(), 178022)
		getAnimeDone <- err
	}()

	manager.PrintPluginPoolMetrics(opts.ID)

	select {
	case err := <-getAnimeDone:
		require.NoError(t, err, "GetAnime returned an error")
	case <-time.After(10 * time.Second):
		t.Fatal("GetAnime did not return")
	}
	require.Eventually(t, func() bool {
		return plugin.store.Get("uiFetchError") != nil || (plugin.store.Get("todo1") != nil && plugin.store.Get("uiFetch") != nil)
	}, 10*time.Second, 20*time.Millisecond)
	require.Nil(t, plugin.store.Get("uiFetchError"))
	require.Equal(t, "1", plugin.store.Get("todo1"))
	require.Equal(t, "data", plugin.store.Get("uiFetch"))
	// The first onGetAnime hook is async: GetAnime returns before its fetch (2 s) finishes.
	require.Eventually(t, func() bool {
		return plugin.store.Get("data") != nil
	}, 10*time.Second, 20*time.Millisecond, "the first onGetAnime hook stores what it fetched")
}

/////////////////////////////////////////////////////////////////////////////////////////////

func TestGojaPluginStore(t *testing.T) {
	payload := `
	function init() {

		$app.onGetAnime((e) => {

			$store.set("anime", e.anime);
			$store.set("value", 42);

			e.next();
		});

		$app.onGetAnime((e) => {

			console.log("Hook 2, value", $store.get("value"));
			console.log("Hook 2, value 2", $store.get("value2"));

			e.next();
		});

	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload

	plugin, _, manager, anilistPlatform, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	m, err := anilistPlatform.GetAnime(t.Context(), 178022)
	if err != nil {
		t.Fatalf("GetAnime returned error: %v", err)
	}

	util.Spew(m.Title)
	util.Spew(m.Synonyms)

	m, err = anilistPlatform.GetAnime(t.Context(), 177709)
	if err != nil {
		t.Fatalf("GetAnime returned error: %v", err)
	}

	util.Spew(m.Title)

	value := plugin.store.Get("value")
	require.NotNil(t, value)

	manager.PrintPluginPoolMetrics(opts.ID)
}

func TestGojaPluginSharedModules(t *testing.T) {
	payload := `
	function init() {
		$shared.define("releaseMask", () => {
			function keyFor(mediaId, episodeNumber) {
				return mediaId + ":" + episodeNumber
			}

			function save(key, value) {
				$store.set(key, value)
				return value
			}

			return {
				keyFor,
				save,
			}
		})

		$app.onGetAnime((e) => {
			const releaseMask = $shared.use("releaseMask")
			releaseMask.save("hook1", releaseMask.keyFor(e.anime.id, 1))
			e.next()
		})

		$app.onGetAnime((e) => {
			const releaseMask = $shared.use("releaseMask")
			releaseMask.save("hook2", releaseMask.keyFor(e.anime.id, 2))
			e.next()
		})

		$ui.register(() => {
			const releaseMask = $shared.use("releaseMask")
			releaseMask.save("ui", releaseMask.keyFor(21, 3))
		})
	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload

	plugin, _, manager, anilistPlatform, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	_, err = anilistPlatform.GetAnime(t.Context(), 178022)
	require.NoError(t, err)

	// the ui should also be able to instantiate the same helper
	require.Equal(t, "178022:1", plugin.store.Get("hook1"))
	require.Equal(t, "178022:2", plugin.store.Get("hook2"))
	require.Equal(t, "21:3", plugin.store.Get("ui"))

	manager.PrintPluginPoolMetrics(opts.ID)
}

func TestGojaPluginSharedModulesSupportConciseArrowFactories(t *testing.T) {
	payload := `
	function init() {
		$shared.define("releaseMaskAdvanced", () => ({
			normalize(value) {
				return String(value || "").trim().toLowerCase()
			},
			makeRecord(mediaId, episodeNumber, title) {
				return {
					key: mediaId + ":" + episodeNumber,
					title: this.normalize(title),
				}
			},
			save(storeKey, record) {
				$store.set(storeKey, record.key + "|" + record.title)
				return record
			},
		}))

		$app.onGetAnime((e) => {
			const helper = $shared.use("releaseMaskAdvanced")
			const record = helper.makeRecord(e.anime.id, 7, "  Advanced Example  ")
			helper.save("advanced-edge", record)
			e.next()
		})
	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload

	plugin, _, manager, anilistPlatform, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	_, err = anilistPlatform.GetAnime(t.Context(), 178022)
	require.NoError(t, err)

	require.Equal(t, "178022:7|advanced example", plugin.store.Get("advanced-edge"))

	manager.PrintPluginPoolMetrics(opts.ID)
}

func TestGojaPluginSharedModulesRejectMissingReturnValue(t *testing.T) {
	payload := `
	function init() {
		$shared.define("broken", () => {})

		$app.onGetAnime((e) => {
			$shared.use("broken")
			e.next()
		})
	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload

	_, _, _, anilistPlatform, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	_, err = anilistPlatform.GetAnime(t.Context(), 178022)
	require.Error(t, err)
	require.Contains(t, err.Error(), "shared module \"broken\" must return a value")
}

func TestGojaPluginSharedModulesRejectDuplicateNames(t *testing.T) {
	payload := `
	function init() {
		$shared.define("releaseMask", () => {
			return { value: 1 }
		})
		$shared.define("releaseMask", () => {
			return { value: 2 }
		})
	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload

	_, _, _, _, _, err := InitTestPlugin(t, opts)
	require.Error(t, err)
	require.Contains(t, err.Error(), "shared module \"releaseMask\" already exists")
}

func TestGojaPluginContextDXHelpers(t *testing.T) {
	payload := `
	function init() {
		$ui.register((ctx) => {
			const settings = ctx.settings.define("panel", { enabled: false, nested: { count: 1 } })
			const unwatch = settings.watch((value) => $store.set("settingsWatch", value.enabled))
			settings.set({ enabled: true })
			settings.set("nested.count", 2)

			const first = ctx.cache.getOrLoad("entry", () => {
				$store.set("cacheCalls", ($store.get("cacheCalls") || 0) + 1)
				return { value: 1 }
			})
			const second = ctx.cache.getOrLoad("entry", () => {
				$store.set("cacheCalls", 99)
				return { value: 99 }
			})
			ctx.cache.set("short", "gone", { ttl: 5 })

			ctx.jobs.debounce("refresh", () => $store.set("debounced", ($store.get("debounced") || 0) + 1), 5)
			ctx.jobs.debounce("refresh", () => $store.set("debounced", ($store.get("debounced") || 0) + 1), 5)

			ctx.jobs.singleflight("load", () => {
				$store.set("singleflightCalls", ($store.get("singleflightCalls") || 0) + 1)
				return Promise.resolve("ok")
			})
			ctx.jobs.singleflight("load", () => {
				$store.set("singleflightCalls", 99)
				return Promise.resolve("bad")
			}).then((value) => $store.set("singleflightResult", value))

			ctx.setTimeout(() => {
				unwatch()
				$store.set("settingsEnabled", settings.get("enabled"))
				$store.set("settingsCount", settings.get("nested.count"))
				$store.set("cacheSame", first.value === second.value && first.value === 1)
				$store.set("cacheExpired", ctx.cache.has("short"))
				$store.set("done", true)
			}, 35)
		})
	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload

	plugin, _, _, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	// Wait for what is checked, not for timers to fire in a given order (#303): the 35 ms timeout
	// and the debounced job. The order of timers and the debounce dropping a replaced call have
	// their own tests below.
	require.Eventually(t, func() bool {
		return plugin.store.Get("done") == true && plugin.store.Get("debounced") != nil && plugin.store.Get("singleflightResult") != nil
	}, 10*time.Second, 10*time.Millisecond)

	require.Equal(t, true, plugin.store.Get("settingsEnabled"))
	require.EqualValues(t, 2, plugin.store.Get("settingsCount"))
	require.Equal(t, true, plugin.store.Get("settingsWatch"))
	require.Equal(t, true, plugin.store.Get("cacheSame"))
	require.EqualValues(t, 1, plugin.store.Get("cacheCalls"))
	require.Equal(t, false, plugin.store.Get("cacheExpired"))
	require.EqualValues(t, 1, plugin.store.Get("debounced"))
	require.EqualValues(t, 1, plugin.store.Get("singleflightCalls"))
	require.Equal(t, "ok", plugin.store.Get("singleflightResult"))
}

// #303: a debounced call whose delay passed while the plugin was still busy (the same turn that
// calls debounce again) is dropped: only the last call runs, as with clearTimeout in JavaScript.
// Before the fix the first call's goroutine had already woken up and queued it, so both ran.
func TestGojaPluginDebounceDropsCallReplacedAfterItsDelayPassed(t *testing.T) {
	payload := `
	function init() {
		$ui.register((ctx) => {
			ctx.jobs.debounce("refresh", () => $store.set("first", ($store.get("first") || 0) + 1), 1)
			// keep the VM busy well past the first call's delay
			const start = Date.now()
			while (Date.now() - start < 50) {}
			ctx.jobs.debounce("refresh", () => $store.set("second", ($store.get("second") || 0) + 1), 1)
		})
	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload

	plugin, _, _, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	// The first call, had it been kept, would have been queued before the second one.
	require.Eventually(t, func() bool {
		return plugin.store.Get("second") != nil
	}, 10*time.Second, 5*time.Millisecond)
	require.EqualValues(t, 1, plugin.store.Get("second"))
	require.Nil(t, plugin.store.Get("first"), "the replaced debounced call ran")
}

// #303: a timeout cancelled after its delay passed, but before it ran (the plugin was busy), never
// runs.
func TestGojaPluginSetTimeoutCancelledAfterItsDelayPassedNeverRuns(t *testing.T) {
	payload := `
	function init() {
		$ui.register((ctx) => {
			const cancel = ctx.setTimeout(() => $store.set("cancelledRan", true), 1)
			const start = Date.now()
			while (Date.now() - start < 50) {}
			cancel()
			ctx.setTimeout(() => $store.set("done", true), 1)
		})
	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload

	plugin, _, _, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		return plugin.store.Get("done") == true
	}, 10*time.Second, 5*time.Millisecond)
	require.Nil(t, plugin.store.Get("cancelledRan"), "the cancelled timeout ran")
}

// #303: timeouts and debounced jobs run in the order of their deadlines (and, for equal delays, in
// the order they were set), like JavaScript timers, even when their delays pass while the plugin
// is busy and the timers wake up together. Before the fix each timer queued its callback from its
// own goroutine, in whatever order those goroutines ran.
func TestGojaPluginTimersRunInDeadlineOrder(t *testing.T) {
	payload := `
	function init() {
		$ui.register((ctx) => {
			const ran = []
			const record = (name) => () => {
				ran.push(name)
				$store.set("ran", ran.join(","))
			}
			// each timer is set after the previous one with a delay at least as long, so the
			// deadlines only go up, however slowly this loop runs
			for (let d = 1; d <= 30; d++) {
				ctx.setTimeout(record("t" + d), d)
				if (d === 5) {
					ctx.jobs.debounce("job", record("debounce5"), 5)
					ctx.setTimeout(record("t5-later"), 5)
				}
			}
			const start = Date.now()
			while (Date.now() - start < 80) {}
		})
	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload

	plugin, _, _, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	want := make([]string, 0, 32)
	for d := 1; d <= 30; d++ {
		want = append(want, fmt.Sprintf("t%d", d))
		if d == 5 {
			want = append(want, "debounce5", "t5-later")
		}
	}
	require.Eventually(t, func() bool {
		ran, _ := plugin.store.Get("ran").(string)
		return len(strings.Split(ran, ",")) == len(want)
	}, 10*time.Second, 5*time.Millisecond)
	require.Equal(t, strings.Join(want, ","), plugin.store.Get("ran"))
}

// #314: an interval that cancels itself in its callback never runs again, even when the plugin was
// busy in that callback past several periods. Each interval had a goroutine that kept queueing a
// run every period, so the runs queued while the callback was busy all ran after the cancel.
func TestGojaPluginSetIntervalCancelledInItsCallbackNeverRunsAgain(t *testing.T) {
	payload := `
	function init() {
		$ui.register((ctx) => {
			let runs = 0
			const cancel = ctx.setInterval(() => {
				runs++
				$store.set("runs", runs)
				// stay busy past many periods before cancelling
				const start = Date.now()
				while (Date.now() - start < 30) {}
				cancel()
			}, 1)
			ctx.setTimeout(() => $store.set("done", true), 200)
		})
	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload

	plugin, _, _, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)
	t.Cleanup(plugin.ClearInterrupt)

	require.Eventually(t, func() bool {
		return plugin.store.Get("done") == true
	}, 10*time.Second, 5*time.Millisecond)
	require.EqualValues(t, 1, plugin.store.Get("runs"), "the interval ran again after cancelling itself")
}

// #314: intervals run in the order of their deadlines with the timeouts, like JavaScript timers,
// also when the plugin is busy past several of them: the interval runs once for the periods it
// missed (no burst), and the timeouts due in between run in their place. Each interval used to
// queue its runs from its own goroutine, out of order with the timeouts, and a run already queued
// when the interval was cancelled still ran.
func TestGojaPluginSetIntervalRunsInDeadlineOrderWithTimeouts(t *testing.T) {
	payload := `
	function init() {
		$ui.register((ctx) => {
			const ran = []
			const record = (name) => {
				ran.push(name)
				$store.set("ran", ran.join(","))
			}
			let ticks = 0
			const cancel = ctx.setInterval(() => {
				ticks++
				record("i" + ticks)
				if (ticks === 3) cancel()
			}, 10)
			ctx.setTimeout(() => record("t25"), 25)
			ctx.setTimeout(() => record("t5"), 5)
			ctx.setTimeout(() => $store.set("done", true), 500)
			// busy past t5, the interval's first period and t25
			const start = Date.now()
			while (Date.now() - start < 40) {}
		})
	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload

	plugin, _, _, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)
	t.Cleanup(plugin.ClearInterrupt)

	require.Eventually(t, func() bool {
		return plugin.store.Get("done") == true
	}, 10*time.Second, 5*time.Millisecond)
	require.Equal(t, "t5,i1,t25,i2,i3", plugin.store.Get("ran"))
}

func TestGojaPluginContextDXPollImmediateRunsInCurrentTurn(t *testing.T) {
	payload := `
	function init() {
		$ui.register((ctx) => {
			// keep this observable from the same register turn.
			ctx.jobs.poll("refresh", () => {
				$store.set("pollCalls", ($store.get("pollCalls") || 0) + 1)
			}, 1000, { immediate: true })

			// immediate should run before register continues.
			$store.set("pollCallsAfterRegister", $store.get("pollCalls") || 0)
		})
	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload

	plugin, _, _, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	require.EqualValues(t, 1, plugin.store.Get("pollCallsAfterRegister"))
	require.EqualValues(t, 1, plugin.store.Get("pollCalls"))
}

// Garceslab Anime: the register callback must run on the UI scheduler, so jobs it queues
// (timers, debounce, watchers) can't run on the UI VM until the callback has returned.
func TestGojaPluginRegisterCallbackIsExclusiveWithScheduledJobs(t *testing.T) {
	payload := `
	function init() {
		$ui.register((ctx) => {
			ctx.setTimeout(() => {
				$store.set("timeoutSawRegisterDone", $store.get("registerDone") === true)
			}, 0)
			ctx.jobs.debounce("refresh", () => {
				$store.set("debounceSawRegisterDone", $store.get("registerDone") === true)
			}, 1)

			// keep using the VM well past both delays
			const start = Date.now()
			let n = 0
			while (Date.now() - start < 100) {
				n = (n + 1) % 1000
			}
			$store.set("registerDone", true)
		})
	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload

	plugin, _, _, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		return plugin.store.Get("timeoutSawRegisterDone") != nil && plugin.store.Get("debounceSawRegisterDone") != nil
	}, 2*time.Second, 10*time.Millisecond)

	require.Equal(t, true, plugin.store.Get("timeoutSawRegisterDone"))
	require.Equal(t, true, plugin.store.Get("debounceSawRegisterDone"))
}

func TestGojaPluginContextDebugDevelopmentOnly(t *testing.T) {
	payload := `
	function init() {
		$app.onGetAnime((e) => {
			$store.set("hookDebugEnabled", $debug.enabled)
			$debug.info("hook-loaded", { mediaId: e.anime.id })
			e.next()
		})

		$ui.register((ctx) => {
			$store.set("debugEnabled", $debug.enabled)
			$debug.info("ui-loaded", { value: 1 })
			$debug.clear()
		})
	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload
	plugin, _, _, anilistPlatform, wsEventManager, err := InitTestPlugin(t, opts)
	require.NoError(t, err)
	_, err = anilistPlatform.GetAnime(t.Context(), 178022)
	require.NoError(t, err)

	require.Equal(t, false, plugin.store.Get("debugEnabled"))
	require.Equal(t, false, plugin.store.Get("hookDebugEnabled"))
	time.Sleep(30 * time.Millisecond)
	_, ok := findTestPluginEvent(wsEventManager, plugin_ui.ServerDebugLogEvent)
	require.False(t, ok)

	opts.ID = "dev-plugin"
	opts.Development = true
	devPlugin, _, _, anilistPlatform, wsEventManager, err := InitTestPlugin(t, opts)
	require.NoError(t, err)
	_, err = anilistPlatform.GetAnime(t.Context(), 178022)
	require.NoError(t, err)
	require.Equal(t, true, devPlugin.store.Get("debugEnabled"))
	require.Equal(t, true, devPlugin.store.Get("hookDebugEnabled"))

	mock, ok := wsEventManager.(*events.MockWSEventManager)
	require.True(t, ok)

	var uiDebugLog *plugin_ui.ServerPluginEvent
	var hookDebugLog *plugin_ui.ServerPluginEvent
	require.Eventually(t, func() bool {
		for _, sentEvent := range mock.Events() {
			payload, ok := sentEvent.Payload.(*plugin_ui.ServerPluginEvent)
			if !ok || payload.Type != plugin_ui.ServerDebugLogEvent {
				continue
			}
			payloadValue, ok := payload.Payload.(plugin_ui.ServerDebugLogEventPayload)
			if !ok {
				continue
			}
			if strings.Contains(payloadValue.Message, "ui-loaded") {
				uiDebugLog = payload
			}
			if strings.Contains(payloadValue.Message, "hook-loaded") {
				hookDebugLog = payload
			}
		}
		return uiDebugLog != nil && hookDebugLog != nil
	}, time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool {
		_, ok := findTestPluginEvent(wsEventManager, plugin_ui.ServerDebugClearEvent)
		return ok
	}, time.Second, 10*time.Millisecond)

	payloadValue, ok := uiDebugLog.Payload.(plugin_ui.ServerDebugLogEventPayload)
	require.True(t, ok)
	require.Equal(t, "info", payloadValue.Level)
	require.Contains(t, payloadValue.Message, "ui-loaded")

	hookPayload, ok := hookDebugLog.Payload.(plugin_ui.ServerDebugLogEventPayload)
	require.True(t, ok)
	require.Equal(t, "info", hookPayload.Level)
	require.Contains(t, hookPayload.Message, "hook-loaded")
}

func findTestPluginEvent(wsEventManager events.WSEventManagerInterface, eventType plugin_ui.ServerEventType) (*plugin_ui.ServerPluginEvent, bool) {
	mock, ok := wsEventManager.(*events.MockWSEventManager)
	if !ok {
		return nil, false
	}

	for _, sentEvent := range mock.Events() {
		payload, ok := sentEvent.Payload.(*plugin_ui.ServerPluginEvent)
		if !ok {
			continue
		}
		if payload.Type == eventType {
			return payload, true
		}
		if payload.Type != "plugin:batch-events" {
			continue
		}
		batch, ok := payload.Payload.(*plugin_ui.BatchedPluginEvents)
		if !ok {
			continue
		}
		for _, pluginEvent := range batch.Events {
			if pluginEvent.Type == eventType {
				return pluginEvent, true
			}
		}
	}

	return nil, false
}

/////////////////////////////////////////////////////////////////////////////////////////////

func TestGojaPluginJsonFieldNames(t *testing.T) {
	payload := `
	function init() {

		$app.onPreUpdateEntryProgress((e) => {
			console.log("pre update entry progress", e)

			$store.set("mediaId", e.mediaId);

			e.next();
		});

	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload

	plugin, _, manager, anilistPlatform, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	err = anilistPlatform.UpdateEntryProgress(t.Context(), 178022, 1, new(1))
	if err != nil {
		t.Fatalf("GetAnime returned error: %v", err)
	}

	mediaId := plugin.store.Get("mediaId")
	require.NotNil(t, mediaId)

	manager.PrintPluginPoolMetrics(opts.ID)
}

/////////////////////////////////////////////////////////////////////////////////////////////

func TestGojaPluginAnilistCustomQuery(t *testing.T) {
	payload := `
	function init() {
		$ui.register((ctx) => {
		const token = $database.anilist.getToken()
			try {
				const res = $anilist.customQuery({ query:` + "`" + `
					query GetOnePiece {
						Media(id: 21) {
							title {
								romaji
								english
								native
								userPreferred
							}
							airingSchedule(perPage: 1, page: 1) {
								nodes {
									episode
									airingAt
								}
							}
							id
						}
					}
				` + "`" + `, variables: {}}, token);

				console.log("res", res)
				$store.set("customQueryTitle", res.Media.title.romaji)
			} catch (e) {
				console.error("Error fetching anime list", e);
			}
		});
	}
	`

	// $anilist.customQuery posts to the current AniList endpoint; point it at a local
	// server so the test doesn't call AniList.
	var gotQuery string
	var gotQueryMu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query string `json:"query"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotQueryMu.Lock()
		gotQuery = body.Query
		gotQueryMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data": {"Media": {"id": 21, "title": {"romaji": "One Piece"}}}}`)
	}))
	defer server.Close()
	transport := anilistapi.NewTransport()
	require.NoError(t, transport.UseCustomAPI(anilistapi.CustomClientConfig{Endpoint: server.URL}))
	t.Cleanup(transport.UseOfficialAPI)
	opts := DefaultTestPluginOptions()
	opts.Payload = payload
	opts.Modules = plugin.AppContextModules{AnilistTransport: transport}

	opts.Permissions = extension.PluginPermissions{
		Scopes: []extension.PluginPermissionScope{
			extension.PluginPermissionAnilist,
			extension.PluginPermissionAnilistToken,
			extension.PluginPermissionDatabase,
		},
	}

	plugin, _, manager, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	manager.PrintPluginPoolMetrics(opts.ID)

	require.Equal(t, "One Piece", plugin.store.Get("customQueryTitle"))
	gotQueryMu.Lock()
	defer gotQueryMu.Unlock()
	require.Contains(t, gotQuery, "query GetOnePiece")
}

/////////////////////////////////////////////////////////////////////////////////////////////

func TestGojaPluginAnilistListAnime(t *testing.T) {
	payload := `
	function init() {

		$ui.register((ctx) => {
		
		try {
			const res = $anilist.listRecentAnime(1, 15, undefined, undefined, undefined)
			console.log("res", res)
			$store.set("recentEpisode", res.Page.airingSchedules[0].episode)
		} catch (e) {
			console.error("Error fetching anime list", e)
		}

        })
	}
	`
	opts := DefaultTestPluginOptions()
	opts.Payload = payload

	opts.Permissions = extension.PluginPermissions{
		Scopes: []extension.PluginPermissionScope{
			extension.PluginPermissionAnilist,
		},
	}

	plugin, _, manager, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	manager.PrintPluginPoolMetrics(opts.ID)

	require.EqualValues(t, 3, plugin.store.Get("recentEpisode"))
}

/////////////////////////////////////////////////////////////////////////////////////////////

func TestGojaPluginStorage(t *testing.T) {
	payload := `
	function init() {

		$app.onGetAnime((e) => {

			if ($storage.get("foo") !== "qux") {
				throw new Error("foo should be qux")
			}

			$storage.set("foo", "anime")
			console.log("foo", $storage.get("foo"))
			$store.set("expectedValue4", "anime")

			e.next();
		});

		$ui.register((ctx) => {
			
			// Test 1: Basic set/get
			$storage.set("foo", "bar")
			console.log("foo", $storage.get("foo"))
			$store.set("expectedValue1", "bar")

			// Test 2: Nested keys, setting parent invalidates children in cache
			$storage.set("user.settings.theme", "light")
			$storage.set("user.settings.lang", "en")
			console.log("user.settings.theme", $storage.get("user.settings.theme"))
			$store.set("nestedTheme1", $storage.get("user.settings.theme"))
			
			// Now set the parent, should invalidate cached children
			$storage.set("user.settings", { theme: "dark", lang: "ja", notifications: true })
			console.log("user.settings", $storage.get("user.settings"))
			
			// Child values should be fresh from DB, not cached
			const themeAfterParentSet = $storage.get("user.settings.theme")
			console.log("user.settings.theme after parent set", themeAfterParentSet)
			$store.set("nestedTheme2", themeAfterParentSet)
			
			// Test 3: Keys and Has methods
			const allKeys = $storage.keys()
			console.log("all keys", allKeys)
			$store.set("hasUserSettings", $storage.has("user.settings"))
			$store.set("hasUserTheme", $storage.has("user.settings.theme"))
			
			// Test 4: Delete nested key
			$storage.remove("user.settings.notifications")
			$store.set("hasNotificationsAfterDelete", $storage.has("user.settings.notifications"))
			
			// Test 5: Sequential updates
			ctx.setTimeout(() => {
				console.log("foo", $storage.get("foo"))
				$storage.set("foo", "baz")
				console.log("foo", $storage.get("foo"))
				$store.set("expectedValue2", "baz")
			}, 1000)

			ctx.setTimeout(() => {
				console.log("foo", $storage.get("foo"))
				$storage.set("foo", "qux")
				console.log("foo", $storage.get("foo"))
				$store.set("expectedValue3", "qux")
				
				// Test that nested access still works
				const finalTheme = $storage.get("user.settings.theme")
				$store.set("finalTheme", finalTheme)
				
				// Test clear operation
				const keysBefore = $storage.keys()
				$store.set("keysBeforeClear", keysBefore.length)
			}, 1500)
			
		})

	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload
	opts.Permissions = extension.PluginPermissions{
		Scopes: []extension.PluginPermissionScope{
			extension.PluginPermissionDatabase,
			extension.PluginPermissionStorage,
		},
	}

	plugin, _, manager, anilistPlatform, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	_ = plugin

	manager.PrintPluginPoolMetrics(opts.ID)

	// Wait for the LAST value the 1.5 s timeout writes (keysBeforeClear), not the first one
	// (expectedValue3): the callback sets expectedValue3, finalTheme and keysBeforeClear one
	// after the other, so on a busy machine the assertions below could run in between.
	// Also not a fixed 2 s: on a busy machine a storage write in the 1 s timeout took 4 s,
	// so the hook ran first.
	require.Eventually(t, func() bool {
		return plugin.store.Get("keysBeforeClear") != nil
	}, 30*time.Second, 10*time.Millisecond)

	_, err = anilistPlatform.GetAnime(t.Context(), 178022)
	require.NoError(t, err)

	// Test basic sequential updates
	expectedValue1 := plugin.store.Get("expectedValue1")
	require.Equal(t, "bar", expectedValue1, "Initial value should be 'bar'")

	expectedValue2 := plugin.store.Get("expectedValue2")
	require.Equal(t, "baz", expectedValue2, "Second value should be 'baz'")

	expectedValue3 := plugin.store.Get("expectedValue3")
	require.Equal(t, "qux", expectedValue3, "Third value should be 'qux'")

	expectedValue4 := plugin.store.Get("expectedValue4")
	require.Equal(t, "anime", expectedValue4, "Final value should be 'anime'")

	// Test nested key cache invalidation
	nestedTheme1 := plugin.store.Get("nestedTheme1")
	require.Equal(t, "light", nestedTheme1, "Initial nested theme should be 'light'")

	nestedTheme2 := plugin.store.Get("nestedTheme2")
	require.Equal(t, "dark", nestedTheme2, "Nested theme after parent set should be 'dark' (cache should be invalidated)")

	finalTheme := plugin.store.Get("finalTheme")
	require.Equal(t, "dark", finalTheme, "Final theme should still be 'dark'")

	// Test has/keys methods
	hasUserSettings := plugin.store.Get("hasUserSettings")
	require.Equal(t, true, hasUserSettings, "user.settings should exist")

	hasUserTheme := plugin.store.Get("hasUserTheme")
	require.Equal(t, true, hasUserTheme, "user.settings.theme should exist")

	hasNotificationsAfterDelete := plugin.store.Get("hasNotificationsAfterDelete")
	require.Equal(t, false, hasNotificationsAfterDelete, "user.settings.notifications should not exist after delete")

	keysBeforeClear := plugin.store.Get("keysBeforeClear")
	require.NotNil(t, keysBeforeClear, "Should have keys before clear")
	require.Greater(t, keysBeforeClear.(int64), int64(0), "Should have at least one key")

}

func TestGojaPluginStorage2(t *testing.T) {
	payload := `
	function init() {

		$app.onGetAnime((e) => {

			console.log("hook", $storage.get("object"))
			e.next();
		});

		$ui.register((ctx) => {
			
			try {
				$storage.set("object", { foo: "bar" })
				const object1 = $storage.get("object")
				console.log("object", object1)
				$store.set("object", object1)
				$storage.set("object", { foo: "bar", baz: { "1": { id: 1 } } })
				const object2 = $storage.get("object")
				console.log("object", object2)
				$store.set("object", object2)

				// Runs after first hook trigger
				ctx.setTimeout(() => {
					$storage.set("object", { foo: "bar", baz: { "1": { id: 1 }, "2": { id: 2 } } })
				}, 1000)
			} catch (e) {
				console.error("Test failed", e)
			}
			
		})

	}
	`

	opts := DefaultTestPluginOptions()
	opts.Payload = payload
	opts.Permissions = extension.PluginPermissions{
		Scopes: []extension.PluginPermissionScope{
			extension.PluginPermissionDatabase,
			extension.PluginPermissionStorage,
		},
	}

	p, _, _, anilistPlatform, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	_ = anilistPlatform

	//manager.PrintPluginPoolMetrics(opts.ID)

	//time.Sleep(2 * time.Second)
	//
	//_, err = anilistPlatform.GetAnime(t.Context(), 178022)
	//require.NoError(t, err)

	// Test basic sequential updates
	object1 := p.store.Get("object")
	require.NotNil(t, object1)
	anilistPlatform.GetAnime(t.Context(), 178022)
	time.Sleep(1500 * time.Millisecond)
	anilistPlatform.GetAnime(t.Context(), 178022)

}

/////////////////////////////////////////////////////////////////////////////////////////////s
