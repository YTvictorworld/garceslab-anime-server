package goja_bindings

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	gojautil "seanime/internal/modules/extensions/application/gojautil"
	"seanime/internal/testutil/leakcheck"
	"sync"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#271): BindFetch started a goroutine per runtime that waited for responses on
// a channel nothing ever closed. A runtime pool that dropped a runtime (a plugin unloaded, or the
// garbage collector emptying the pool) left that goroutine running, and the goroutine kept the
// whole runtime in memory.
func TestBindFetchLeavesNoGoroutineOrRuntimeBehind(t *testing.T) {
	const runtimes = 20
	base := leakcheck.Baseline(t)

	var freed atomic.Int32
	for range runtimes {
		vm := goja.New()
		BindFetch("leak-test", vm, new(sync.Mutex))
		leakcheck.Track(vm, &freed)
	}

	leakcheck.Goroutines(t, base+2)
	leakcheck.Collected(t, &freed, runtimes)
}

// The plugin UI runtime binds fetch with its scheduler; it had the same loop.
func TestBindFetchScheduledLeavesNoGoroutineOrRuntimeBehind(t *testing.T) {
	const runtimes = 20
	scheduler := gojautil.NewScheduler()
	t.Cleanup(scheduler.Stop)
	base := leakcheck.Baseline(t)

	var freed atomic.Int32
	for range runtimes {
		vm := goja.New()
		BindFetchScheduled("leak-test", vm, scheduler, []string{"*"})
		leakcheck.Track(vm, &freed)
	}

	leakcheck.Goroutines(t, base+2)
	leakcheck.Collected(t, &freed, runtimes)
}

// A runtime dropped while one of its requests is still running is freed once that request has
// settled its promise, and nothing stays running.
func TestBindFetchFreesTheRuntimeAfterItsLastRequest(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(server.Close)
	base := leakcheck.Baseline(t)

	var freed atomic.Int32
	settled := make(chan struct{})
	func() {
		vm := goja.New()
		lock := new(sync.Mutex)
		BindFetch("leak-test", vm, lock)
		require.NoError(t, vm.Set("settled", func() { close(settled) }))
		lock.Lock()
		_, err := vm.RunString(`fetch(` + "`" + server.URL + "`" + `).then(() => settled())`)
		lock.Unlock()
		require.NoError(t, err)
		leakcheck.Track(vm, &freed)
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the request never reached the test server")
	}
	close(release)

	select {
	case <-settled:
	case <-time.After(5 * time.Second):
		t.Fatal("the promise of a dropped runtime was never settled")
	}

	server.CloseClientConnections()
	leakcheck.Collected(t, &freed, 1)
	// The test server's own connection goroutines may take a moment to end.
	leakcheck.Goroutines(t, base+4)
}
