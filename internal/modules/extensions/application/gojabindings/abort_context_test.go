package goja_bindings

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	gojautil "seanime/internal/modules/extensions/application/gojautil"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

func TestAbortContextStateAndReason(t *testing.T) {
	t.Run("default abort state and reason", func(t *testing.T) {
		vm, _ := newAbortTestRuntime(t)

		val, err := vm.RunString(`
			(() => {
				const controller = new AbortContext();
				const signal = controller.signal;
				const initialAborted = signal.aborted;

				controller.abort();
				const defaultReason = String(signal.reason);

				controller.abort("ignored");

				return {
					initialAborted,
					finalAborted: signal.aborted,
					defaultReason,
					finalReason: String(signal.reason),
				};
			})()
		`)
		require.NoError(t, err)

		obj := val.ToObject(vm)
		require.False(t, obj.Get("initialAborted").ToBoolean())
		require.True(t, obj.Get("finalAborted").ToBoolean())
		require.Contains(t, obj.Get("defaultReason").String(), "context canceled")
		require.Equal(t, obj.Get("defaultReason").String(), obj.Get("finalReason").String())
	})

	t.Run("custom abort reason", func(t *testing.T) {
		vm, _ := newAbortTestRuntime(t)

		val, err := vm.RunString(`
			(() => {
				const controller = new AbortContext();
				controller.abort("Custom reason");
				return {
					aborted: controller.signal.aborted,
					reason: controller.signal.reason,
				};
			})()
		`)
		require.NoError(t, err)

		obj := val.ToObject(vm)
		require.True(t, obj.Get("aborted").ToBoolean())
		require.Equal(t, "Custom reason", obj.Get("reason").String())
	})
}

func TestAbortContextAbortListeners(t *testing.T) {
	t.Run("listener fires once when registered before abort", func(t *testing.T) {
		vm, scheduler := newAbortTestRuntime(t)

		var count atomic.Int32
		reasons := make(chan string, 1)
		vm.Set("recordAbort", func(reason string) {
			count.Add(1)
			reasons <- reason
		})

		_, err := runOnScheduler(scheduler, vm, `
			(() => {
				const controller = new AbortContext();
				controller.signal.addEventListener("abort", () => {
					recordAbort(String(controller.signal.reason));
				});
				controller.abort("first");
				controller.abort("second");
			})();
		`)
		require.NoError(t, err)

		select {
		case reason := <-reasons:
			require.Equal(t, "first", reason)
		case <-time.After(time.Second):
			t.Fatal("abort listener was not called")
		}

		require.Eventually(t, func() bool {
			return count.Load() == 1
		}, time.Second, 10*time.Millisecond)
		time.Sleep(50 * time.Millisecond)
		require.Equal(t, int32(1), count.Load())
	})

	t.Run("listener added after abort fires asynchronously", func(t *testing.T) {
		vm, scheduler := newAbortTestRuntime(t)

		reasons := make(chan string, 1)
		vm.Set("recordAbort", func(reason string) {
			reasons <- reason
		})

		_, err := runOnScheduler(scheduler, vm, `
			(() => {
				const controller = new AbortContext();
				controller.abort("late-reason");
				controller.signal.addEventListener("abort", () => {
					recordAbort(String(controller.signal.reason));
				});
			})();
		`)
		require.NoError(t, err)

		select {
		case reason := <-reasons:
			require.Equal(t, "late-reason", reason)
		case <-time.After(time.Second):
			t.Fatal("late abort listener was not called")
		}
	})
}

func TestAbortContextWithFetch(t *testing.T) {
	t.Run("already aborted signal rejects before request starts", func(t *testing.T) {
		vm, scheduler := newAbortTestRuntime(t)

		var requestCount atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestCount.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		bindSchedulerFetch(t, vm, scheduler)

		promise := runPromiseOnScheduler(t, scheduler, vm, fmt.Sprintf(`
			(() => {
				const controller = new AbortContext();
				controller.abort("request aborted");
				return fetch(%q, {
					signal: controller.signal,
				});
			})()
		`, server.URL))
		result := waitForPromiseOnScheduler(t, scheduler, promise, goja.PromiseStateRejected)
		require.Equal(t, "request aborted", result)
		require.Equal(t, int32(0), requestCount.Load())
	})

	t.Run("in-flight request is canceled through signal context", func(t *testing.T) {
		vm, scheduler := newAbortTestRuntime(t)

		started := make(chan struct{})
		canceled := make(chan struct{})
		var startedOnce sync.Once
		var canceledOnce sync.Once

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			startedOnce.Do(func() { close(started) })

			select {
			case <-r.Context().Done():
				canceledOnce.Do(func() { close(canceled) })
			case <-time.After(2 * time.Second):
				w.WriteHeader(http.StatusGatewayTimeout)
			}
		}))
		defer server.Close()

		bindSchedulerFetch(t, vm, scheduler)

		promise := runPromiseOnScheduler(t, scheduler, vm, fmt.Sprintf(`
			(() => {
				globalThis.controller = new AbortContext();
				return fetch(%q, {
					signal: controller.signal,
				});
			})()
		`, server.URL))

		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("request never reached test server")
		}

		_, err := runOnScheduler(scheduler, vm, `controller.abort("stop-now")`)
		require.NoError(t, err)

		select {
		case <-canceled:
		case <-time.After(2 * time.Second):
			t.Fatal("request context was not canceled")
		}

		result := waitForPromiseOnScheduler(t, scheduler, promise, goja.PromiseStateRejected)
		require.Contains(t, result, "canceled")
	})
}

func newAbortTestRuntime(t *testing.T) (*goja.Runtime, *gojautil.Scheduler) {
	t.Helper()

	vm := goja.New()
	scheduler := gojautil.NewScheduler()
	BindAbortContext(vm, scheduler)
	t.Cleanup(scheduler.Stop)

	return vm, scheduler
}

// runOnScheduler runs code on the scheduler's goroutine, which is where plugin/ui runs every JS
// call. The scheduler also runs the abort listeners and the fetch callbacks, so running the code
// from the test goroutine instead would race with them.
func runOnScheduler(scheduler *gojautil.Scheduler, vm *goja.Runtime, code string) (goja.Value, error) {
	var val goja.Value
	var runErr error
	err := scheduler.Schedule(func() error {
		val, runErr = vm.RunString(code)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return val, runErr
}

// runPromiseOnScheduler runs code that returns a promise on the scheduler and returns the promise.
func runPromiseOnScheduler(t *testing.T, scheduler *gojautil.Scheduler, vm *goja.Runtime, code string) *goja.Promise {
	t.Helper()

	var promise *goja.Promise
	var runErr error
	require.NoError(t, scheduler.Schedule(func() error {
		val, err := vm.RunString(code)
		if err != nil {
			runErr = err
			return nil
		}
		promise, _ = val.Export().(*goja.Promise)
		return nil
	}))
	require.NoError(t, runErr)
	require.NotNil(t, promise, "value should export to a promise")
	return promise
}

// bindSchedulerFetch binds fetch the way plugin/ui does: its callbacks run on the scheduler.
func bindSchedulerFetch(t *testing.T, vm *goja.Runtime, scheduler *gojautil.Scheduler) {
	t.Helper()

	f := NewFetch("", vm, []string{"*"})
	vm.Set("fetch", f.Fetch)
	go func() {
		for fn := range f.ResponseChannel() {
			scheduler.ScheduleAsync(func() error {
				fn()
				return nil
			})
		}
	}()
	t.Cleanup(f.Close)
}

// waitForPromiseOnScheduler waits for the promise to reach the expected state, reading it on the
// scheduler, and returns its result as a string.
func waitForPromiseOnScheduler(t *testing.T, scheduler *gojautil.Scheduler, promise *goja.Promise, expected goja.PromiseState) string {
	t.Helper()

	var result string
	require.Eventually(t, func() bool {
		reached := false
		err := scheduler.Schedule(func() error {
			if promise.State() == expected {
				reached = true
				result = promise.Result().String()
			}
			return nil
		})
		return err == nil && reached
	}, 2*time.Second, 10*time.Millisecond)
	return result
}

// waitForPromiseStateLocked waits for a promise of a runtime bound with BindFetch, whose response
// loop holds lock (the runtime's lock BindFetch was given) while it settles promises (as the
// extension providers wait for theirs), then calls check with the result while holding the lock.
func waitForPromiseStateLocked(t *testing.T, lock *sync.Mutex, promise *goja.Promise, expected goja.PromiseState, check func(result goja.Value)) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	require.NoError(t, gojautil.WaitForPromiseLocked(ctx, lock, promise))

	lock.Lock()
	defer lock.Unlock()
	require.Equal(t, expected, promise.State())
	check(promise.Result())
}
