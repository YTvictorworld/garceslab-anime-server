package gojautil

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/dop251/goja"
)

// WaitForPromise blocks until the promise settles or the context is canceled.
func WaitForPromise(ctx context.Context, promise *goja.Promise) error {
	return waitForPromise(ctx, nil, promise)
}

func waitForPromise(ctx context.Context, mu sync.Locker, promise *goja.Promise) error {
	if promise == nil {
		return fmt.Errorf("cannot wait for nil promise")
	}

	if ctx == nil {
		ctx = context.Background()
	}

	for promiseState(promise, mu) == goja.PromiseStatePending {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		time.Sleep(10 * time.Millisecond)
	}

	return nil
}

// Garceslab Anime: WaitForPromiseLocked is WaitForPromise for a runtime shared through its runtime lock (RuntimeLocks).
// It reads the promise state only while holding mu (which the caller must not hold), so it doesn't
// race with the goroutine that settles the promise. Read the result while holding mu as well.
func WaitForPromiseLocked(ctx context.Context, mu sync.Locker, promise *goja.Promise) error {
	return waitForPromise(ctx, mu, promise)
}

func promiseState(promise *goja.Promise, mu sync.Locker) goja.PromiseState {
	if mu == nil {
		return promise.State()
	}
	mu.Lock()
	defer mu.Unlock()
	return promise.State()
}

// Garceslab Anime (#154): BindAwaitLocked binds $await for a runtime owned through its runtime lock (RuntimeLocks)
// (mu), such as a plugin hook pool runtime. JS on such a runtime always runs with mu held, so
// $await releases mu while it waits: the promise is settled by a callback that needs the runtime
// (BindFetch's request goroutines, the runtime's RuntimeQueue), and holding mu would deadlock. The state
// is read with mu held, and mu is held again when $await returns to the script.
func BindAwaitLocked(vm *goja.Runtime, mu sync.Locker) {
	vm.Set("$await", func(promise goja.Value) (goja.Value, error) {
		p, ok := promise.Export().(*goja.Promise)
		if !ok {
			return promise, nil
		}

		mu.Unlock()
		err := WaitForPromiseLocked(context.Background(), mu, p)
		mu.Lock()
		if err != nil {
			return nil, err
		}

		if p.State() == goja.PromiseStateRejected {
			return nil, fmt.Errorf("promise rejected: %v", p.Result())
		}
		return p.Result(), nil
	})
}

// BindAwait binds the $await function to the Goja runtime.
// Hooks don't wait for promises to resolve, so $await is used to wrap a promise and wait for it to resolve.
func BindAwait(vm *goja.Runtime) {
	vm.Set("$await", func(promise goja.Value) (goja.Value, error) {
		if promise, ok := promise.Export().(*goja.Promise); ok {
			if err := WaitForPromise(context.Background(), promise); err != nil {
				return nil, err
			}

			// If the promise is rejected, return the error
			if promise.State() == goja.PromiseStateRejected {
				err := promise.Result()
				return nil, fmt.Errorf("promise rejected: %v", err)
			}

			// If the promise is fulfilled, return the result
			res := promise.Result()
			return res, nil
		}

		// If the promise is not a Goja promise, return the value as is
		return promise, nil
	})
}
