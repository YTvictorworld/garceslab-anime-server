package extension_repo

import (
	"context"
	"seanime/internal/modules/extensions/application/plugin"
	"testing"

	"seanime/internal/events"
	"seanime/internal/hook"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	goja_runtime "seanime/internal/modules/extensions/application/gojaruntime"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/util"

	"github.com/stretchr/testify/require"
)

func reloadTestProviderExtension(version string) *extension.Extension {
	return &extension.Extension{
		ID:       "reload-pool-provider",
		Name:     "reload pool provider",
		Version:  "0.1.0",
		Language: extension.LanguageJavascript,
		Type:     extension.TypeAnimeTorrentProvider,
		Payload: `
class Provider {
  search() { return [{ name: "` + version + `" }] }
  smartSearch() { return [] }
  getTorrentInfoHash(torrent) { return "" }
  getTorrentMagnetLink() { return "" }
  getLatest() { return [] }
  getSettings() { return { canSmartSearch: false, smartSearchFilters: [], supportsAdult: false, type: "main" } }
}
`,
	}
}

// Garceslab Anime (#285): "reload all" unloads every extension provider and loads it again from
// its file. The unload didn't delete the provider's runtime pool, and the new load got that same
// pool back: its runtimes had already run the old code (and were bound to the old load's stopped
// store and scheduler), so the provider kept running the old code until the server restarted.
func TestProviderReloadRunsTheNewCode(t *testing.T) {
	logger := util.NewLogger()
	manager := goja_runtime.NewManager(logger)
	ws := events.NewMockWSEventManager(logger)

	search := func(p *GojaAnimeTorrentProvider) string {
		t.Helper()
		res, err := p.callClassMethod(context.Background(), "search")
		require.NoError(t, err)
		return res.([]any)[0].(map[string]any)["name"].(string)
	}

	ext1 := reloadTestProviderExtension("old")
	_, old, err := NewGojaAnimeTorrentProvider(ext1, ext1.Language, logger, manager, ws, plugin.NewAppContext())
	require.NoError(t, err)
	require.Equal(t, "old", search(old))
	old.ClearInterrupt() // unload, as "reload all" does

	ext2 := reloadTestProviderExtension("new")
	_, reloaded, err := NewGojaAnimeTorrentProvider(ext2, ext2.Language, logger, manager, ws, plugin.NewAppContext())
	require.NoError(t, err)
	t.Cleanup(reloaded.ClearInterrupt)

	require.NotSame(t, old.pool, reloaded.pool, "the reloaded provider got the old load's runtimes")
	require.Equal(t, "new", search(reloaded))
}

// A reload unloads the old load of a plugin, possibly after its next load is already registered
// under the same ID (a reload's cleanup used to delete the pool by ID, in the background). That
// late unload must not touch the next load: before, it deleted the pool registered under the ID
// (which the next load had even reused), and the next load's hooks failed with "plugin pool not
// found".
func TestPluginLateUnloadKeepsTheNextLoad(t *testing.T) {
	hook.SetGlobalHookManager(hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()}))
	env := newPluginLeakEnv(t)
	payload := `
function init() {
	$app.onGetAnime((e) => {
		$store.set("ran", true)
		e.next()
	})
}`

	old, err := env.load(t, "late-unload-plugin", payload)
	require.NoError(t, err)
	next, err := env.load(t, "late-unload-plugin", payload)
	require.NoError(t, err)
	t.Cleanup(next.ClearInterrupt)

	old.ClearInterrupt() // the old load's cleanup, after the next load

	err = hook.GlobalHookManager.OnGetAnime().Trigger(&platform.GetAnimeEvent{Anime: &anilist.BaseAnime{ID: 1}})
	require.NoError(t, err)
	require.Equal(t, true, next.store.Get("ran"), "the next load's hook didn't run")
	require.Nil(t, old.store.Get("ran"), "the unloaded load's hook ran")
}

// A hook of an old load that still runs once the next load is registered (it was triggered before
// the old load's hooks were unbound) runs on its own load's runtimes, with its own store. Looking
// the pool up by plugin ID ran it on the next load's runtimes: the old code wrote into the next
// load's store.
func TestPluginHooksRunOnTheirOwnLoadsRuntimes(t *testing.T) {
	hook.SetGlobalHookManager(hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()}))
	env := newPluginLeakEnv(t)
	payload := `
function init() {
	$app.onGetAnime((e) => {
		$store.set("hits", ($store.get("hits") || 0) + 1)
		e.next()
	})
}`

	old, err := env.load(t, "own-pool-plugin", payload)
	require.NoError(t, err)
	t.Cleanup(old.ClearInterrupt)
	next, err := env.load(t, "own-pool-plugin", payload)
	require.NoError(t, err)
	t.Cleanup(next.ClearInterrupt)

	// Both loads' hooks are bound: the old one's runs as a late hook would.
	err = hook.GlobalHookManager.OnGetAnime().Trigger(&platform.GetAnimeEvent{Anime: &anilist.BaseAnime{ID: 1}})
	require.NoError(t, err)

	require.EqualValues(t, 1, old.store.Get("hits"), "the old load's hook didn't run on its own runtimes")
	require.EqualValues(t, 1, next.store.Get("hits"), "the next load's store got the old load's hook")
}
