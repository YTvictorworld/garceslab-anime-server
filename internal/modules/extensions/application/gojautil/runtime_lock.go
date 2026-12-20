package gojautil

import (
	"runtime"
	"sync"
	"weak"

	"github.com/dop251/goja"
)

// Garceslab Anime: a goja.Runtime is not goroutine-safe. Runtimes that are not driven by a Scheduler
// (the extension provider pools) run JS on the goroutine that called into them and also on the
// goroutines that deliver async results (BindFetch's requests). The runtime's lock is the mutex
// that every one of those goroutines holds while it runs code on, or reads values from, the runtime.
//
// RuntimeLocks holds the lock of each runtime. It holds the runtime weakly, so the lock goes away
// with the runtime. Refactor step S-18b (e): it was a package-level registry (RuntimeLock(vm));
// now the JavaScript runtime manager owns one (goja_runtime.Manager.RuntimeLock) and gives the
// lock of a runtime to the bindings that need it (BindFetch, BindChromeDP). The zero value is
// ready to use; it must not be copied after first use.
type RuntimeLocks struct {
	locks sync.Map // weak.Pointer[goja.Runtime] -> *sync.Mutex
}

// For returns the lock that serialises access to vm outside a Scheduler: always the same one for
// the same runtime.
func (r *RuntimeLocks) For(vm *goja.Runtime) *sync.Mutex {
	key := weak.Make(vm)
	if mu, ok := r.locks.Load(key); ok {
		return mu.(*sync.Mutex)
	}
	mu, loaded := r.locks.LoadOrStore(key, &sync.Mutex{})
	if !loaded {
		runtime.AddCleanup(vm, func(k weak.Pointer[goja.Runtime]) {
			r.locks.Delete(k)
		}, key)
	}
	return mu.(*sync.Mutex)
}
