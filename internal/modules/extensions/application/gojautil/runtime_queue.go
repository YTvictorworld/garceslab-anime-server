package gojautil

import (
	"fmt"
	"runtime/debug"
	"sync"
)

// Garceslab Anime (#154): AsyncScheduler is what a binding needs to run a callback later on the
// runtime it was bound to (a watch callback, a promise resolve, a command's output). The plugin UI
// runtime uses its Scheduler. A pool runtime uses its own RuntimeQueue: it must not use the UI
// scheduler, because a hook may be using that pool runtime on another goroutine at that moment.
type AsyncScheduler interface {
	ScheduleAsync(fn func() error)
}

var _ AsyncScheduler = (*Scheduler)(nil)
var _ AsyncScheduler = (*RuntimeQueue)(nil)

// RuntimeQueue runs callbacks for one runtime that is not driven by a Scheduler (a plugin hook
// pool runtime, an extension provider runtime). Those runtimes are owned by whoever holds their
// RuntimeLock: the hook or provider call that borrowed the runtime, BindFetch's request goroutines, and
// this queue. A callback runs only while the queue holds the lock, so it never runs at the same
// time as a hook on the same runtime; it waits until the hook is done (or releases the lock in
// $await).
//
// Callbacks run one at a time, in the order they were scheduled, on a goroutine started when the
// queue gets work and that ends when the queue is empty, so an idle runtime keeps no goroutine. Errors and panics
// are passed to events (the plugin's scheduler), whose exception handler sees them on its own
// goroutine, as it did when these callbacks ran on it. Once events is stopped, callbacks are dropped.
type RuntimeQueue struct {
	lock   sync.Locker
	events *Scheduler

	mu       sync.Mutex
	jobs     []func() error
	draining bool
}

// NewRuntimeQueue returns the queue for the runtime that lock (its lock in RuntimeLocks) belongs to.
func NewRuntimeQueue(lock sync.Locker, events *Scheduler) *RuntimeQueue {
	return &RuntimeQueue{lock: lock, events: events}
}

// ScheduleAsync queues fn to run on the queue's runtime. It never blocks and never runs fn on the
// calling goroutine, so it can be called from code that holds the runtime lock.
func (q *RuntimeQueue) ScheduleAsync(fn func() error) {
	if q.stopped() {
		return
	}
	q.mu.Lock()
	q.jobs = append(q.jobs, fn)
	start := !q.draining
	q.draining = true
	q.mu.Unlock()
	if start {
		go q.drain()
	}
}

func (q *RuntimeQueue) stopped() bool {
	if q.events == nil {
		return false
	}
	select {
	case <-q.events.Done():
		return true
	default:
		return false
	}
}

func (q *RuntimeQueue) drain() {
	for {
		q.mu.Lock()
		if len(q.jobs) == 0 {
			q.draining = false
			q.mu.Unlock()
			return
		}
		fn := q.jobs[0]
		q.jobs[0] = nil
		q.jobs = q.jobs[1:]
		q.mu.Unlock()

		if q.stopped() {
			continue
		}
		// The lock is taken per callback, so a hook waiting in $await gets the runtime back
		// between two callbacks.
		if err := q.run(fn); err != nil && q.events != nil {
			q.events.ScheduleAsync(func() error { return err })
		}
	}
}

func (q *RuntimeQueue) run(fn func() error) (err error) {
	q.lock.Lock()
	defer q.lock.Unlock()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic in async job: %v\n%s", r, debug.Stack())
		}
	}()
	return fn()
}
