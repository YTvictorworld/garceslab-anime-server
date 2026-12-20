package plugin_ui

import (
	"container/heap"
	"sync"
	"time"
)

// Garceslab Anime (#303): timerQueue runs a plugin context's timers (ctx.setTimeout,
// ctx.jobs.debounce and, since #314, ctx.setInterval) on the UI scheduler the way JavaScript runs
// timers: earliest deadline first, and a timer cancelled before it ran never runs.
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
//
// #314: ctx.setInterval had the same problem with a goroutine per interval: the interval's next
// tick could already be queued when its callback cancelled it, so it ran once more, and it had no
// order with the timeouts. An interval is now a timer of this queue that drain puts back with its
// next deadline after each run, unless it was cancelled meanwhile (also from its own callback).
type timerQueue struct {
	scheduler asyncScheduler
	now       func() time.Time
	// afterFunc starts the Go timer that calls f after d; it returns the function that stops it.
	afterFunc func(d time.Duration, f func()) (stop func() bool)

	mu      sync.Mutex
	nextID  uint64
	pending timerHeap // the timers not run or cancelled yet, earliest deadline first
	closed  bool      // clear ran (the context stopped): nothing is armed any more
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
	index    int // position in the heap; -1 once the timer left it (ran, cancelled or cleared)
	// period is the interval of a ctx.setInterval timer (0 for a one-shot timer): after each run
	// drain queues it again for its next deadline, unless cancelled is set.
	period    time.Duration
	cancelled bool
}

// minInterval is the shortest period of an interval: one of 0 would be due again within the
// drain that ran it, which would then never end.
const minInterval = time.Millisecond

// timerHeap orders the pending timers by deadline, then by id (#307 review: a scan of every
// pending timer for each due one made draining many timers quadratic). It is a container/heap
// and only used under timerQueue.mu.
type timerHeap []*queuedTimer

func (h timerHeap) Len() int { return len(h) }
func (h timerHeap) Less(i, j int) bool {
	if h[i].deadline.Equal(h[j].deadline) {
		return h[i].id < h[j].id
	}
	return h[i].deadline.Before(h[j].deadline)
}
func (h timerHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index = i
	h[j].index = j
}
func (h *timerHeap) Push(x any) {
	t := x.(*queuedTimer)
	t.index = len(*h)
	*h = append(*h, t)
}
func (h *timerHeap) Pop() any {
	old := *h
	t := old[len(old)-1]
	old[len(old)-1] = nil
	*h = old[:len(old)-1]
	t.index = -1
	return t
}

func newTimerQueue(scheduler asyncScheduler) *timerQueue {
	return &timerQueue{
		scheduler: scheduler,
		now:       time.Now,
		afterFunc: func(d time.Duration, f func()) func() bool {
			return time.AfterFunc(d, f).Stop
		},
	}
}

// add runs fn on the scheduler once delay has passed, after every timer with an earlier deadline.
// The returned function cancels it; it does nothing once fn has started.
func (q *timerQueue) add(delay time.Duration, fn func() error) (cancel func()) {
	if delay < 0 {
		delay = 0
	}
	return q.push(delay, 0, fn)
}

// addInterval runs fn on the scheduler every period (at least minInterval), in deadline order
// with the other timers, until the returned function is called. Cancelling from fn itself stops
// it too: it is not queued again.
func (q *timerQueue) addInterval(period time.Duration, fn func() error) (cancel func()) {
	if period < minInterval {
		period = minInterval
	}
	return q.push(period, period, fn)
}

func (q *timerQueue) push(delay, period time.Duration, fn func() error) (cancel func()) {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return func() {}
	}
	q.nextID++
	t := &queuedTimer{id: q.nextID, deadline: q.now().Add(delay), fn: fn, period: period}
	heap.Push(&q.pending, t)
	q.mu.Unlock()

	q.arm(t, delay)
	return func() { q.cancel(t) }
}

// arm starts the Go timer that queues a drain once t is due (t is already in the queue).
func (q *timerQueue) arm(t *queuedTimer, delay time.Duration) {
	stop := q.afterFunc(delay, func() {
		q.scheduler.ScheduleAsync(q.drain)
	})

	q.mu.Lock()
	queued := t.index >= 0
	if queued {
		t.stop = stop
	}
	q.mu.Unlock()

	if !queued {
		// cancelled or cleared before the Go timer existed: don't let it hold the queue until it fires
		stop()
	}
}

// requeue puts an interval that just ran back in the queue for its next period: one period after
// its last deadline, or after now if the VM was busy past that (the missed periods are skipped,
// not run in a burst). It does nothing for a one-shot timer, a cancelled interval or once the
// queue was cleared.
func (q *timerQueue) requeue(t *queuedTimer) {
	q.mu.Lock()
	if t.period <= 0 || t.cancelled || q.closed {
		q.mu.Unlock()
		return
	}
	now := q.now()
	t.deadline = t.deadline.Add(t.period)
	if !t.deadline.After(now) {
		t.deadline = now.Add(t.period)
	}
	t.stop = nil
	heap.Push(&q.pending, t)
	delay := t.deadline.Sub(now)
	q.mu.Unlock()

	q.arm(t, delay)
}

func (q *timerQueue) cancel(t *queuedTimer) {
	q.mu.Lock()
	t.cancelled = true // an interval running right now is not queued again
	queued := t.index >= 0
	if queued {
		heap.Remove(&q.pending, t.index)
	}
	stop := t.stop
	q.mu.Unlock()

	if queued && stop != nil {
		stop()
	}
}

// clear cancels every pending timer (the context is stopping). An interval running right now is
// not queued again, and timers added afterwards are never armed.
func (q *timerQueue) clear() {
	q.mu.Lock()
	q.closed = true
	timers := q.pending
	q.pending = nil
	for _, t := range timers {
		t.index = -1
	}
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
// queueing another drain for the timers left. An interval is queued again for its next period
// after its run, whether it failed or not (as in JavaScript), unless it was cancelled meanwhile.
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
				q.requeue(t)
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

	if len(q.pending) == 0 || q.pending[0].deadline.After(cutoff) {
		return nil
	}
	return heap.Pop(&q.pending).(*queuedTimer)
}

// len is the number of timers that haven't run or been cancelled yet.
func (q *timerQueue) len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.pending)
}
