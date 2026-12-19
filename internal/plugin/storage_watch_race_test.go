package plugin

import (
	"fmt"
	"sync"
	"testing"

	extension "seanime/internal/modules/extensions/contracts"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#285): $storage.watch of the same key from several runtimes of a plugin at once
// (its UI and its hooks) keeps every watcher. Each watch read the key's watchers and stored them
// back with its own added, so two at once lost one (and appended into the same array: a data race
// under -race).
func TestStorageConcurrentWatchesOfTheSameKeyKeepEveryWatcher(t *testing.T) {
	appCtx, logger := newStorageTestAppContext(t)
	ext := &extension.Extension{ID: t.Name()}
	const runtimes = 32

	storages := make([]*Storage, runtimes)
	for i := range storages {
		storages[i], _, _ = bindTestStorageFor(t, appCtx, logger, ext)
	}
	noop := goja.Callable(func(goja.Value, ...goja.Value) (goja.Value, error) { return goja.Undefined(), nil })

	for round := range 10 {
		key := fmt.Sprintf("key-%d", round)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for _, storage := range storages {
			wg.Go(func() {
				<-start
				storage.Watch(key, noop) // each binder's own runtime, as in a plugin
			})
		}
		close(start)
		wg.Wait()

		subscribers, _ := storages[0].state.keySubscribers.Get(key)
		require.Len(t, subscribers, runtimes, "watchers of %s were lost", key)
	}
}

// Cancelling a watch while a value is being sent to it doesn't close the channel during the send
// (a data race under -race; the panic it could cause was hidden by a recover).
func TestStorageWatchCancelDuringNotifyIsSafe(t *testing.T) {
	for range 200 {
		sub := &storageSubscriber{channel: make(chan interface{}, 1)}
		var wg sync.WaitGroup
		wg.Go(func() { sub.notify("value") })
		wg.Go(sub.close)
		wg.Wait()
	}
}
