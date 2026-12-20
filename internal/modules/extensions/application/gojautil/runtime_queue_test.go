package gojautil

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#154): callbacks run one at a time, in order, and only while the queue holds
// the runtime lock, so never while its owner (a hook) is using the runtime.
func TestRuntimeQueueWaitsForTheOwnerAndKeepsOrder(t *testing.T) {
	s := NewScheduler()
	t.Cleanup(s.Stop)
	var lock sync.Mutex
	q := NewRuntimeQueue(&lock, s)

	lock.Lock() // a hook owns the runtime
	var got []int
	done := make(chan struct{})
	for i := 0; i < 50; i++ {
		q.ScheduleAsync(func() error {
			got = append(got, i) // guarded by lock, which the queue holds
			if i == 49 {
				close(done)
			}
			return nil
		})
	}

	select {
	case <-done:
		t.Fatal("a callback ran while the owner held the runtime")
	case <-time.After(50 * time.Millisecond):
	}
	lock.Unlock() // the hook is done

	<-done
	lock.Lock()
	defer lock.Unlock()
	want := make([]int, 50)
	for i := range want {
		want[i] = i
	}
	require.Equal(t, want, got)
}

// Errors and panics go to the scheduler's exception handler, on the scheduler goroutine, as they
// did when these callbacks ran there.
func TestRuntimeQueueReportsErrorsAndPanicsToTheScheduler(t *testing.T) {
	s := NewScheduler()
	t.Cleanup(s.Stop)
	errs := make(chan error, 2)
	s.SetOnException(func(err error) { errs <- err })
	var lock sync.Mutex
	q := NewRuntimeQueue(&lock, s)

	q.ScheduleAsync(func() error { return errors.New("boom") })
	q.ScheduleAsync(func() error { panic("bang") })

	require.ErrorContains(t, <-errs, "boom")
	require.ErrorContains(t, <-errs, "bang")
}

// After the plugin is unloaded (its scheduler stopped) callbacks are dropped.
func TestRuntimeQueueDropsCallbacksAfterStop(t *testing.T) {
	s := NewScheduler()
	var lock sync.Mutex
	q := NewRuntimeQueue(&lock, s)
	s.Stop()

	ran := make(chan struct{}, 1)
	q.ScheduleAsync(func() error { ran <- struct{}{}; return nil })

	// The queue's drain goroutine is gone once draining is false; nothing ran.
	require.Eventually(t, func() bool {
		q.mu.Lock()
		defer q.mu.Unlock()
		return !q.draining
	}, time.Second, time.Millisecond)
	require.Empty(t, ran)
}
