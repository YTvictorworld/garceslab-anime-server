package gojautil

// Garceslab Anime (refactor step S-18b (e)): what the per-VM runtime lock registry does, recorded
// before it stopped being a package variable (now a RuntimeLocks the runtime manager owns; the
// tests changed only in that). Every piece that runs code on a pooled runtime (the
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
	var locks RuntimeLocks
	a, b := goja.New(), goja.New()

	la := locks.For(a)
	require.Same(t, la, locks.For(a), "the same runtime always gets the same lock")
	require.NotSame(t, la, locks.For(b), "another runtime gets its own lock")

	la.Lock()
	require.True(t, locks.For(b).TryLock(), "holding one runtime's lock doesn't block another's")
	locks.For(b).Unlock()
	la.Unlock()

	runtime.KeepAlive(a)
	runtime.KeepAlive(b)
}

func TestRuntimeLockFirstCallsAgree(t *testing.T) {
	var locks RuntimeLocks
	for range 50 {
		vm := goja.New()
		const n = 16
		got := make([]*sync.Mutex, n)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range n {
			wg.Go(func() {
				<-start
				got[i] = locks.For(vm)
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
	var locks RuntimeLocks
	// Let earlier tests' runtimes go first, so the count only moves with this test's.
	for range 5 {
		runtime.GC()
	}
	time.Sleep(20 * time.Millisecond)
	before := runtimeLockEntries(&locks)
	func() {
		for range 20 {
			_ = locks.For(goja.New())
		}
	}()
	require.GreaterOrEqual(t, runtimeLockEntries(&locks), before+1)

	deadline := time.Now().Add(10 * time.Second)
	for runtimeLockEntries(&locks) > before && time.Now().Before(deadline) {
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
	}
	require.LessOrEqual(t, runtimeLockEntries(&locks), before, "the registry must not keep the locks of collected runtimes")
}

// runtimeLockEntries is how many runtimes the registry holds a lock for.
func runtimeLockEntries(locks *RuntimeLocks) int {
	n := 0
	locks.locks.Range(func(_, _ any) bool {
		n++
		return true
	})
	return n
}

// Each registry has its own locks: runtimes of one runtime manager never share a lock with
// another manager's (S-18b (e)).
func TestRuntimeLocksAreTheRegistrys(t *testing.T) {
	var one, two RuntimeLocks
	vm := goja.New()
	require.Same(t, one.For(vm), one.For(vm))
	require.NotSame(t, one.For(vm), two.For(vm))
	runtime.KeepAlive(vm)
}
