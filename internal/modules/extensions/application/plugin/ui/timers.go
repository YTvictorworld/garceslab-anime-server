package plugin_ui

import (
	"sync"
	"time"
)

// Garceslab Anime (#303): timerQueue runs a plugin context's one-shot timers (ctx.setTimeout and
// ctx.jobs.debounce) on the UI scheduler the way JavaScript runs timers: earliest deadline first,
// and a timer cancelled before it ran never runs.
//
// Each timer used to have its own goroutine that waited and then queued the callback on the
// scheduler. On a loaded machine the goroutine of a 5 ms timer could wake up after the one of a
// 35 ms timer set in the same turn, so the later callback ran first. And a timer cancelled after
// its goroutine had woken up (a second debounce call, or the cancel function, in a turn that
// outlasted the delay) still ran: the debounced job ran twice.
//
// Now each timer's Go timer only asks the scheduler to drain the queue. drain runs on the VM and
// runs, earliest first, every timer whose deadline has passed, so a late wake-up can't reorder
// them: whichever drain runs first runs the earlier timer first. Cancelling removes the timer from
// the queue, and since a timer is taken out of the queue on the VM right before it runs, a cancel
// from JavaScript (also on the VM) always wins over a wake-up that already happened.
type timerQueue struct {
	scheduler asyncScheduler
	now       func() time.Time
	// afterFunc starts the Go timer that calls f after d; it returns the function that stops it.
	afterFunc func(d time.Duration, f func()) (stop func() bool)

	mu      sync.Mutex
	nextID  uint64
	pending map[uint64]*queuedTimer
}

// asyncScheduler is the part of the UI scheduler timerQueue uses.
type asyncScheduler interface {
	ScheduleAsync(fn func() error)
}

type queuedTimer struct {
	id       uint64 // also the order of timers with the same deadline: the order they were set in
	deadline time.Time
	fn       func() error
	stop     func() bool
}

func newTimerQueue(scheduler asyncScheduler) *timerQueue {
	return &timerQueue{
		scheduler: scheduler,
		now:       time.Now,
		afterFunc: func(d time.Duration, f func()) func() bool {
			return time.AfterFunc(d, f).Stop
		},
		pending: make(map[uint64]*queuedTimer),
	}
}

// add runs fn on the scheduler once delay has passed, after every timer with an earlier deadline.
// The returned function cancels it; it does nothing once fn has started.
func (q *timerQueue) add(delay time.Duration, fn func() error) (cancel func()) {
	if delay < 0 {
		delay = 0
	}

	q.mu.Lock()
	q.nextID++
	t := &queuedTimer{id: q.nextID, deadline: q.now().Add(delay), fn: fn}
	q.pending[t.id] = t
	q.mu.Unlock()

	stop := q.afterFunc(delay, func() {
		q.scheduler.ScheduleAsync(q.drain)
	})

	q.mu.Lock()
	if _, ok := q.pending[t.id]; ok {
		t.stop = stop
	}
	q.mu.Unlock()

	return func() { q.cancel(t.id) }
}

func (q *timerQueue) cancel(id uint64) {
	q.mu.Lock()
	t, ok := q.pending[id]
	delete(q.pending, id)
	q.mu.Unlock()

	if ok && t.stop != nil {
		t.stop()
	}
}

// clear cancels every pending timer (the context is stopping).
func (q *timerQueue) clear() {
	q.mu.Lock()
	timers := q.pending
	q.pending = make(map[uint64]*queuedTimer)
	q.mu.Unlock()

	for _, t := range timers {
		if t.stop != nil {
			t.stop()
		}
	}
}

// drain runs on the scheduler. It runs the timers that were due when it started, earliest first,
// each one taken out of the queue right before it runs (so a callback can still cancel a later
// one). It stops at the first error (or panic) and reports it, as a single timer's job did, after
// queueing another drain for the timers left.
func (q *timerQueue) drain() (err error) {
	cutoff := q.now()
	for {
		t := q.popDue(cutoff)
		if t == nil {
			return nil
		}
		failed := true
		func() {
			defer func() {
				if failed {
					q.scheduler.ScheduleAsync(q.drain)
				}
			}()
			err = t.fn()
			failed = err != nil
		}()
		if err != nil {
			return err
		}
	}
}

func (q *timerQueue) popDue(cutoff time.Time) *queuedTimer {
	q.mu.Lock()
	defer q.mu.Unlock()

	var next *queuedTimer
	for _, t := range q.pending {
		if t.deadline.After(cutoff) {
			continue
		}
		if next == nil || t.deadline.Before(next.deadline) || (t.deadline.Equal(next.deadline) && t.id < next.id) {
			next = t
		}
	}
	if next != nil {
		delete(q.pending, next.id)
	}
	return next
}

// len is the number of timers that haven't run or been cancelled yet.
func (q *timerQueue) len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.pending)
}
