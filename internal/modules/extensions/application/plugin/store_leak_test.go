package plugin

import (
	"fmt"
	"sync"
	"testing"

	gojautil "seanime/internal/modules/extensions/application/gojautil"
	"seanime/internal/testutil/leakcheck"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#271): watching a key that is already watched replaces the old watcher (only
// the last callback runs), but the old watcher's goroutine was never stopped: Stop closes only
// the watchers in the map. Every plugin hook runtime that ran the same $store.watch left one.
func TestStoreWatchingAKeyAgainLeavesNoGoroutineAfterStop(t *testing.T) {
	scheduler := gojautil.NewScheduler()
	t.Cleanup(scheduler.Stop)
	base := leakcheck.Baseline(t)

	store := NewStore[string, any](nil)
	vm := goja.New()
	store.Bind(vm, scheduler)
	_, err := vm.RunString(`
		for (let i = 0; i < 10; i++) {
			$store.watch("key", () => {})
		}
	`)
	require.NoError(t, err)
	store.Stop()

	leakcheck.Goroutines(t, base+2)
}

// Only the last watcher of a key runs, as before.
func TestStoreWatchingAKeyAgainKeepsOnlyTheLastCallback(t *testing.T) {
	store, vm, scheduler := bindTestStore(t, nil)
	calls := make(chan string, 10)
	require.NoError(t, vm.Set("called", func(name string) { calls <- name }))
	require.NoError(t, scheduler.Schedule(func() error {
		_, err := vm.RunString(`
			$store.watch("key", () => called("first"))
			$store.watch("key", () => called("second"))
		`)
		return err
	}))

	store.Set("key", 1)
	require.Equal(t, "second", <-calls)
	require.NoError(t, scheduler.Schedule(func() error { return nil })) // let queued callbacks run
	require.Empty(t, calls)
}

// The function $store.watch returns can still be called after the plugin is unloaded (Stop), and
// a value set while the store stops is dropped: both closed a closed channel or sent on one,
// a panic.
func TestStoreWatchCancelAndSetAfterStopDoNotPanic(t *testing.T) {
	scheduler := gojautil.NewScheduler()
	t.Cleanup(scheduler.Stop)

	for i := range 50 {
		store := NewStore[string, any](nil)
		vm := goja.New()
		store.Bind(vm, scheduler)
		cancel, err := vm.RunString(`$store.watch("key", () => {})`)
		require.NoError(t, err)

		var wg sync.WaitGroup
		for j := range 5 {
			wg.Go(func() { store.Set("key", fmt.Sprint(i, j)) })
		}
		store.Stop()
		wg.Wait()

		fn, ok := goja.AssertFunction(cancel)
		require.True(t, ok)
		// On the scheduler, which runs the watch callbacks on vm.
		require.NoError(t, scheduler.Schedule(func() error {
			_, err := fn(goja.Undefined())
			return err
		}), "cancelling a watcher after Stop")
	}
}
