package plugin

import (
	"sync"
	"testing"

	"seanime/internal/events"
	extension "seanime/internal/modules/extensions/contracts"

	"github.com/dop251/goja"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#298): the app refreshes the plugin context's modules (SetModulesPartial, on
// settings save, library path change, module refresh) while plugin code reads them when it calls
// the API. SetModulesPartial wrote the fields with no synchronization: a data race (under -race).
// The two goroutines below have no happens-before edge between the write and the read, so the race
// detector reports the race on every run, whatever order they run in.
func TestPluginCallDuringModulesRefreshIsRaceFree(t *testing.T) {
	logger := zerolog.Nop()
	appCtx := NewAppContext()
	appCtx.SetModulesPartial(AppContextModules{WSEventManager: events.NewMockWSEventManager(&logger)})

	vm := goja.New()
	appCtx.BindApp(vm, &logger, &extension.Extension{ID: "test-ext", Name: "Test"})
	getClientIds, ok := goja.AssertFunction(vm.Get("$app").ToObject(vm).Get("getClientIds"))
	require.True(t, ok)

	paths := []string{"/anime"}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { // the app refreshes the modules
		defer wg.Done()
		appCtx.SetModulesPartial(AppContextModules{
			WSEventManager:    events.NewMockWSEventManager(&logger),
			AnimeLibraryPaths: &paths,
		})
	}()
	var callErr error
	go func() { // a plugin calls $app.getClientIds() at the same time
		defer wg.Done()
		_, callErr = getClientIds(goja.Undefined())
	}()
	wg.Wait()
	require.NoError(t, callErr)

	// The refresh is kept: later calls see the new modules.
	impl := appCtx.(*AppContextImpl)
	got, ok := impl.mods().animeLibraryPaths.Get()
	require.True(t, ok)
	require.Equal(t, paths, got)
}
