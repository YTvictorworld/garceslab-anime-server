package extension_repo

// Benchmarks of the extension runtime (refactor step S-18b moves it; run them before and after a
// move to see it costs nothing):
//
//	go test ./internal/modules/extensions/application/extensionrepo -run '^$' -bench 'GojaProviderStartup|PluginHookDispatch' -benchmem

import (
	"seanime/internal/events"
	"seanime/internal/hook"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	goja_runtime "seanime/internal/modules/extensions/application/gojaruntime"
	"seanime/internal/modules/extensions/application/plugin"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/util"
	"testing"

	"github.com/stretchr/testify/require"
)

// BenchmarkGojaProviderStartup measures starting the JavaScript VM of a torrent provider
// extension (what loading or reloading an extension does), then stopping it.
func BenchmarkGojaProviderStartup(b *testing.B) {
	logger := util.NewLogger()
	runtimeManager := goja_runtime.NewManager(logger)
	wsEventManager := events.NewMockWSEventManager(logger)
	ext := &extension.Extension{
		ID:       "bench-provider",
		Name:     "bench provider",
		Version:  "0.1.0",
		Language: extension.LanguageJavascript,
		Type:     extension.TypeAnimeTorrentProvider,
		Payload:  asyncAnimeTorrentProviderPayload,
	}
	appContext := plugin.NewAppContext() // the repository's, shared by every provider it loads
	b.ReportAllocs()
	for b.Loop() {
		_, provider, err := NewGojaAnimeTorrentProvider(ext, ext.Language, logger, runtimeManager, wsEventManager, appContext)
		if err != nil {
			b.Fatal(err)
		}
		provider.ClearInterrupt()
	}
}

// BenchmarkPluginHookDispatch measures one hook event going through a plugin's JavaScript hook
// (the plugin's VM pool, the event's conversion and e.next()).
func BenchmarkPluginHookDispatch(b *testing.B) {
	opts := DefaultTestPluginOptions()
	opts.ID = "bench-hook-plugin"
	opts.Payload = `
function init() {
	$app.onGetAnime((e) => {
		e.next();
	});
}
`
	p, _, _, _, _, err := InitTestPlugin(b, opts)
	require.NoError(b, err)
	b.Cleanup(p.ClearInterrupt)

	title := "Bench Anime"
	event := &platform.GetAnimeEvent{Anime: &anilist.BaseAnime{ID: 1234, Title: &anilist.BaseAnime_Title{English: &title}}}
	b.ReportAllocs()
	for b.Loop() {
		if err := hook.GlobalHookManager.OnGetAnime().Trigger(event); err != nil {
			b.Fatal(err)
		}
	}
}
