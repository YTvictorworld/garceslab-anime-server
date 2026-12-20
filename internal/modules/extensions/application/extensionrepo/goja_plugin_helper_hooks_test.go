package extension_repo

// Garceslab Anime (refactor step S-18b (e)): the plugin test helper (InitTestPlugin) builds a
// plugin and an AniList platform; the platform's hooks must reach the plugin's handlers, in the
// order they were registered, and stop once the plugin is unloaded. Recorded before the helper
// stopped sharing a package-level hook manager with them.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestInitTestPluginPlatformHooksReachThePlugin(t *testing.T) {
	opts := DefaultTestPluginOptions()
	opts.ID = "helper-hooks-plugin"
	opts.Payload = `
	function init() {
		$app.onGetAnime((e) => {
			$store.set("calls", ($store.get("calls") || "") + "first;")
			e.next()
		})
		$app.onGetAnime((e) => {
			$store.set("calls", ($store.get("calls") || "") + "second:" + e.anime.id + ";")
			e.next()
		})
	}
	`

	p, _, _, anilistPlatform, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)

	_, err = anilistPlatform.GetAnime(t.Context(), 178022)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return p.store.Get("calls") == "first;second:178022;"
	}, 5*time.Second, 10*time.Millisecond, "got %v", p.store.Get("calls"))

	p.ClearInterrupt()
	_, err = anilistPlatform.GetAnime(t.Context(), 178022)
	require.NoError(t, err)
	time.Sleep(100 * time.Millisecond)
	require.Equal(t, "first;second:178022;", p.store.Get("calls"), "no hook runs after the plugin is unloaded")
}
