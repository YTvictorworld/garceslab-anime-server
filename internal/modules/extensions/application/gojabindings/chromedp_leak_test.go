package goja_bindings

import (
	"sync/atomic"
	"testing"

	gojautil "seanime/internal/modules/extensions/application/gojautil"
	"seanime/internal/testutil/leakcheck"
	"sync"

	"github.com/dop251/goja"
)

// Garceslab Anime (#271): every extension and plugin runtime binds ChromeDP, which started a
// goroutine per runtime that waited for results on a channel nothing ever closed. A runtime pool
// that dropped a runtime left it running.
func TestBindChromeDPLeavesNoGoroutineOrRuntimeBehind(t *testing.T) {
	const runtimes = 20
	base := leakcheck.Baseline(t)

	var freed atomic.Int32
	for range runtimes {
		vm := goja.New()
		BindChromeDP(vm, new(sync.Mutex))
		leakcheck.Track(vm, &freed)
	}

	leakcheck.Goroutines(t, base+2)
	leakcheck.Collected(t, &freed, runtimes)
}

// The plugin UI runtime binds ChromeDP with its scheduler; it had the same loop.
func TestBindChromeDPWithSchedulerLeavesNoGoroutineOrRuntimeBehind(t *testing.T) {
	const runtimes = 20
	scheduler := gojautil.NewScheduler()
	t.Cleanup(scheduler.Stop)
	base := leakcheck.Baseline(t)

	var freed atomic.Int32
	for range runtimes {
		vm := goja.New()
		BindChromeDPWithScheduler(vm, scheduler)
		leakcheck.Track(vm, &freed)
	}

	leakcheck.Goroutines(t, base+2)
	leakcheck.Collected(t, &freed, runtimes)
}
