package plugin

import (
	"testing"
	"time"

	extension "seanime/internal/modules/extensions/contracts"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#285): the storage watchers of a plugin's next load keep working when the
// previous load is unloaded after it (a late cleanup). The state was registered per plugin ID, so
// both loads shared it, and the old load's Stop closed the next load's watchers.
func TestStorageLateStopOfThePreviousLoadKeepsTheNextLoadsWatchers(t *testing.T) {
	appCtx, logger := newStorageTestAppContext(t)
	extID := t.Name()

	old, _, _ := bindTestStorageFor(t, appCtx, logger, &extension.Extension{ID: extID})
	next, runtime, scheduler := bindTestStorageFor(t, appCtx, logger, &extension.Extension{ID: extID})

	updates := make(chan interface{}, 1)
	var cancel goja.Callable
	require.NoError(t, scheduler.Schedule(func() error {
		_ = runtime.Set("record", func(value interface{}) { updates <- value })
		callbackValue, err := runtime.RunString("(function(value) { record(value); })")
		if err != nil {
			return err
		}
		callback, _ := goja.AssertFunction(callbackValue)
		cancel, _ = goja.AssertFunction(next.Watch("key", callback))
		return nil
	}))
	t.Cleanup(func() {
		_ = scheduler.Schedule(func() error {
			_, err := cancel(goja.Undefined())
			return err
		})
	})

	old.Stop() // the previous load's late cleanup

	require.NoError(t, next.Set("key", "value"))
	select {
	case value := <-updates:
		require.Equal(t, "value", value)
	case <-time.After(5 * time.Second):
		t.Fatal("the next load's watcher was stopped by the previous load's cleanup")
	}
}
