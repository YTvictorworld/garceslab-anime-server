package extension_repo

import (
	"sync"
	"testing"
	"time"

	"seanime/internal/hook"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/testutil/leakcheck"
	"seanime/internal/util"

	"github.com/stretchr/testify/require"
)

func reloadTestTorrentProvider(id string) extension.Extension {
	ext := *reloadTestProviderExtension("v1")
	ext.ID = id
	ext.Name = id
	ext.ManifestURI = "http://127.0.0.1:1/" + id + ".json"
	ext.Author = "Test"
	ext.Lang = "en"
	ext.Description = "test"
	return ext
}

// "Reload all" (now reachable over HTTP), the startup load and a single reload must never unload and
// load external extensions at the same time (#294 review): their unloads and loads interleaved.
// The hook holds the first load section until another one enters it (or for a while, once the
// others wait for the lock instead).
func TestExtensionLoadsDoNotOverlap(t *testing.T) {
	repo, dir := newExternalExtensionTestRepository(t)
	writeTestExternalExtension(t, dir, reloadTestTorrentProvider("overlap-provider"))

	var (
		mu        sync.Mutex
		active    int
		maxActive int
		entries   int
		second    = make(chan struct{})
	)
	repo.loadSectionHook = func() {
		mu.Lock()
		active++
		entries++
		if active > maxActive {
			maxActive = active
		}
		n := entries
		mu.Unlock()
		switch n {
		case 1:
			select {
			case <-second:
			case <-time.After(300 * time.Millisecond):
			}
		case 2:
			close(second)
		}
		// The section is over once the caller returns; counting the hook's own span is enough
		// to see two sections inside at once.
		mu.Lock()
		active--
		mu.Unlock()
	}

	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); repo.ReloadAllExternalExtensions() }()
	go func() { defer wg.Done(); repo.ReloadExternalExtensions() }()
	go func() { defer wg.Done(); repo.ReloadExternalExtension("overlap-provider") }()
	wg.Wait()
	repo.loadSectionHook = nil

	require.Equal(t, 3, entries)
	require.Equal(t, 1, maxActive, "two extension loads ran at the same time")
	_, ok := repo.gojaExtensions.Get("overlap-provider")
	require.True(t, ok)
	repo.interruptExternalGojaExtensionVMs()
}

// A new load of an extension that replaces a running one stops it (#294 review). Set overwrote the
// previous load without stopping it, so a load that lost a race (two loads at once, before the
// loads were serialised) kept running, hooks included, and nothing could stop it any more. The
// duplicate-id sanity check doesn't cover that race: both loads pass it before either registers.
func TestReplacedExtensionLoadIsStopped(t *testing.T) {
	hook.SetGlobalHookManager(hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()}))
	env := newPluginLeakEnv(t)
	repo, _ := newExternalExtensionTestRepository(t)
	// Each running load of the plugin adds 1 to the anime id.
	payload := `
function init() {
	$app.onGetAnime((e) => {
		e.anime.id = e.anime.id + 1
		e.next()
	})
	$ui.register((ctx) => { ctx.state(0) })
}`
	runningLoads := func() int {
		t.Helper()
		anime := &anilist.BaseAnime{ID: 0}
		require.NoError(t, hook.GlobalHookManager.OnGetAnime().Trigger(&platform.GetAnimeEvent{Anime: anime}))
		return anime.ID
	}

	base := leakcheck.Baseline(t)
	first, err := env.load(t, "replaced-plugin", payload)
	require.NoError(t, err)
	second, err := env.load(t, "replaced-plugin", payload)
	require.NoError(t, err)
	require.Equal(t, 2, runningLoads())

	repo.setGojaExtension("replaced-plugin", first)
	repo.setGojaExtension("replaced-plugin", second)
	require.Equal(t, 1, runningLoads(), "the replaced load of the plugin is still running")
	require.True(t, first.interrupted.Load(), "the replaced load was not stopped")

	// Unloading what the repository knows about now stops everything.
	repo.interruptExternalGojaExtensionVMs()
	require.Equal(t, 0, runningLoads())
	leakcheck.Goroutines(t, base+3)
}

// "Reload all" from the web during startup's load (which allows only some types) must wait for it
// and then reload every type (#294 review). It ran with startup's narrowed types and dropped the
// extensions of the other types.
func TestReloadAllWaitsForStartupLoad(t *testing.T) {
	repo, dir := newExternalExtensionTestRepository(t)
	writeTestExternalExtension(t, dir, reloadTestTorrentProvider("startup-provider"))

	release := make(chan struct{})
	inWrapper := make(chan struct{})
	wrapperDone := make(chan struct{})
	go func() {
		defer close(wrapperDone)
		repo.LoadOnlyWrapper([]extension.Type{extension.TypeCustomSource}, func() {
			repo.ReloadExternalExtensions()
			close(inWrapper)
			<-release
		})
	}()
	<-inWrapper

	reloadDone := make(chan struct{})
	go func() {
		defer close(reloadDone)
		repo.ReloadAllExternalExtensions()
	}()
	select {
	case <-reloadDone: // ran during the startup load (the bug)
	case <-time.After(300 * time.Millisecond): // waits for it
	}
	close(release)
	<-wrapperDone
	<-reloadDone

	_, ok := repo.gojaExtensions.Get("startup-provider")
	require.True(t, ok, "reload all ran with startup's narrowed types and skipped the provider")
	repo.interruptExternalGojaExtensionVMs()
}
