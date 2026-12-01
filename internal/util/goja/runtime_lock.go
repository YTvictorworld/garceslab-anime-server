package gojautil

import (
	"runtime"
	"sync"
	"weak"

	"github.com/dop251/goja"
)

// Garceslab Anime: a goja.Runtime is not goroutine-safe. Runtimes that are not driven by a Scheduler
// (the extension provider pools) run JS on the goroutine that called into them and also on the
// goroutine that delivers async results (BindFetch's response loop). RuntimeLock returns the mutex
// that every one of those goroutines holds while it runs code on, or reads values from, the runtime.
//
// The registry holds the runtime weakly, so the lock goes away with the runtime.
var runtimeLocks sync.Map // weak.Pointer[goja.Runtime] -> *sync.Mutex

// RuntimeLock returns the lock that serialises access to vm outside a Scheduler.
func RuntimeLock(vm *goja.Runtime) *sync.Mutex {
	key := weak.Make(vm)
	if mu, ok := runtimeLocks.Load(key); ok {
		return mu.(*sync.Mutex)
	}
	mu, loaded := runtimeLocks.LoadOrStore(key, &sync.Mutex{})
	if !loaded {
		runtime.AddCleanup(vm, func(k weak.Pointer[goja.Runtime]) {
			runtimeLocks.Delete(k)
		}, key)
	}
	return mu.(*sync.Mutex)
}
