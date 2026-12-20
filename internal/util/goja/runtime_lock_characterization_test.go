package gojautil

// Garceslab Anime (refactor step S-18b (e)): what the per-VM runtime lock registry does, recorded
// before it stops being a package variable. Every piece that runs code on a pooled runtime (the
// pool, the provider calls, the fetch and ChromeDP callbacks) must get the same lock for the same
// runtime, a different one for another runtime, and the entry must go away with the runtime.

import (
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

func TestRuntimeLockIsOnePerRuntime(t *testing.T) {
	a, b := goja.New(), goja.New()

	la := RuntimeLock(a)
	require.Same(t, la, RuntimeLock(a), "the same runtime always gets the same lock")
	require.NotSame(t, la, RuntimeLock(b), "another runtime gets its own lock")

	la.Lock()
	require.True(t, RuntimeLock(b).TryLock(), "holding one runtime's lock doesn't block another's")
	RuntimeLock(b).Unlock()
	la.Unlock()

	runtime.KeepAlive(a)
	runtime.KeepAlive(b)
}

func TestRuntimeLockFirstCallsAgree(t *testing.T) {
	for range 50 {
		vm := goja.New()
		const n = 16
		got := make([]*sync.Mutex, n)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range n {
			wg.Go(func() {
				<-start
				got[i] = RuntimeLock(vm)
			})
		}
		close(start)
		wg.Wait()
		for i := 1; i < n; i++ {
			require.Same(t, got[0], got[i], "concurrent first calls for one runtime must share the lock")
		}
		runtime.KeepAlive(vm)
	}
}

func TestRuntimeLockGoesAwayWithTheRuntime(t *testing.T) {
	// Let earlier tests' runtimes go first, so the count only moves with this test's.
	for range 5 {
		runtime.GC()
	}
	time.Sleep(20 * time.Millisecond)
	before := runtimeLockEntries()
	func() {
		for range 20 {
			_ = RuntimeLock(goja.New())
		}
	}()
	require.GreaterOrEqual(t, runtimeLockEntries(), before+1)

	deadline := time.Now().Add(10 * time.Second)
	for runtimeLockEntries() > before && time.Now().Before(deadline) {
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
	}
	require.LessOrEqual(t, runtimeLockEntries(), before, "the registry must not keep the locks of collected runtimes")
}

// runtimeLockEntries is how many runtimes the registry holds a lock for.
func runtimeLockEntries() int {
	n := 0
	runtimeLocks.Range(func(_, _ any) bool {
		n++
		return true
	})
	return n
}
