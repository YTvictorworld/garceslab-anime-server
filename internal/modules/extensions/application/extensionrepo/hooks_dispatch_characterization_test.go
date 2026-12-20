package extension_repo

// Characterization of what plugins see of a hook (S-18b (d), #51), recorded before the hook
// manager was passed in instead of read from the global one: the order of Go handlers and the JS
// handlers of two plugins, the event as JavaScript sees it, changes made by one handler seen by
// the next, preventDefault from JavaScript, and no more calls once a plugin is unloaded.
// Golden file: testdata/hooks_dispatch_characterization.golden (UPDATE_HOOK_GOLDEN=1 rewrites it).

import (
	"fmt"
	"seanime/internal/events"
	"seanime/internal/hook"
	"seanime/internal/hook/hooktest"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	goja_runtime "seanime/internal/modules/extensions/application/gojaruntime"
	"seanime/internal/modules/extensions/application/plugin"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	"seanime/internal/util"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// useDispatchHookManager makes hm the manager the test's plugins bind their hooks to.
func useDispatchHookManager(t *testing.T, hm hook.Manager, _ plugin.AppContext) {
	t.Helper()
	prev := hook.GlobalHookManager
	hook.SetGlobalHookManager(hm)
	t.Cleanup(func() { hook.SetGlobalHookManager(prev) })
}

func newDispatchTestPlugin(t *testing.T, appContext plugin.AppContext, id, payload string) *GojaPlugin {
	t.Helper()
	logger := util.NewLogger()
	ext := newTestPluginExtension(TestPluginOptions{ID: id, Payload: payload, Language: extension.LanguageJavascript})
	p, _, err := NewGojaPlugin(ext, extension.LanguageJavascript, logger, goja_runtime.NewManager(logger), events.NewMockWSEventManager(logger), appContext, func(string) {})
	require.NoError(t, err)
	t.Cleanup(p.ClearInterrupt)
	return p
}

func TestCharPluginHookDispatch(t *testing.T) {
	hm := hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()})
	appContext := plugin.NewAppContext()
	useDispatchHookManager(t, hm, appContext)

	var mu sync.Mutex
	var out strings.Builder
	logf := func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(&out, format+"\n", args...)
	}
	title := func(e hook_resolver.Resolver) string { return *e.(*platform.GetAnimeEvent).Anime.Title.English }

	hm.OnGetAnime().BindFunc(func(e hook_resolver.Resolver) error {
		logf("go handler bound first: %q", title(e))
		return e.Next()
	})
	pluginHook := func(name string) string {
		return fmt.Sprintf(`
		function init() {
			$app.onGetAnime((e) => {
				$store.set("seen", JSON.stringify(e))
				$store.set("idAndTitle", e.anime.id + " " + e.anime.title.english)
				e.anime.title.english = e.anime.title.english + " +%s"
				e.next()
			})
			$app.onGetAnimeDetails((e) => {
				$store.set("details", e.anime.id)
				e.preventDefault()
				e.next()
			})
		}`, name)
	}
	a := newDispatchTestPlugin(t, appContext, "hook-plugin-a", pluginHook("A"))
	b := newDispatchTestPlugin(t, appContext, "hook-plugin-b", pluginHook("B"))
	hm.OnGetAnime().BindFunc(func(e hook_resolver.Resolver) error {
		logf("go handler bound last: %q", title(e))
		return e.Next()
	})

	event := &platform.GetAnimeEvent{Anime: &anilist.BaseAnime{ID: 21, Title: &anilist.BaseAnime_Title{English: new("Hook Show")}}}
	require.NoError(t, hm.OnGetAnime().Trigger(event))
	logf("after Trigger: %q, default prevented %v", *event.Anime.Title.English, event.DefaultPrevented)
	for _, p := range []*GojaPlugin{a, b} {
		logf("%s saw: %v | %v", p.ext.ID, p.store.Get("idAndTitle"), p.store.Get("seen"))
	}

	details := &platform.GetAnimeDetailsEvent{Anime: &anilist.AnimeDetailsById_Media{ID: 22}}
	require.NoError(t, hm.OnGetAnimeDetails().Trigger(details))
	logf("details: default prevented %v, plugin a got %v, plugin b got %v", details.DefaultPrevented, a.store.Get("details"), b.store.Get("details"))

	a.ClearInterrupt()
	event = &platform.GetAnimeEvent{Anime: &anilist.BaseAnime{ID: 21, Title: &anilist.BaseAnime_Title{English: new("Hook Show")}}}
	require.NoError(t, hm.OnGetAnime().Trigger(event))
	logf("after unloading plugin a: %q", *event.Anime.Title.English)
	logf("handlers left on OnGetAnime: %d, on OnGetAnimeDetails: %d", hm.OnGetAnime().Length(), hm.OnGetAnimeDetails().Length())

	hooktest.AssertGolden(t, "testdata/hooks_dispatch_characterization.golden", out.String())
}
