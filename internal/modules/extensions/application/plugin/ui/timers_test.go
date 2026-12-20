package plugin_ui

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// manualScheduler queues the jobs and runs them only when the test says so.
type manualScheduler struct {
	mu   sync.Mutex
	jobs []func() error
}

func (s *manualScheduler) ScheduleAsync(fn func() error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobs = append(s.jobs, fn)
}

// runAll runs the queued jobs (and the ones they queue) in order and returns their errors.
func (s *manualScheduler) runAll() []error {
	var errs []error
	for {
		s.mu.Lock()
		if len(s.jobs) == 0 {
			s.mu.Unlock()
			return errs
		}
		job := s.jobs[0]
		s.jobs = s.jobs[1:]
		s.mu.Unlock()
		if err := job(); err != nil {
			errs = append(errs, err)
		}
	}
}

// manualTimers is a timerQueue on a manual clock whose Go timers fire only when the test says so,
// in any order: it stands for a loaded machine, where a timer's goroutine can wake up late.
type manualTimers struct {
	*timerQueue
	scheduler *manualScheduler
	now       time.Time
	wakeUps   []func()
	stopped   []bool
}

func newManualTimers() *manualTimers {
	m := &manualTimers{scheduler: &manualScheduler{}, now: time.Unix(1000, 0)}
	m.timerQueue = newTimerQueue(m.scheduler)
	m.timerQueue.now = func() time.Time { return m.now }
	m.timerQueue.afterFunc = func(_ time.Duration, f func()) func() bool {
		i := len(m.wakeUps)
		m.wakeUps = append(m.wakeUps, f)
		m.stopped = append(m.stopped, false)
		return func() bool { m.stopped[i] = true; return true }
	}
	return m
}

func (m *manualTimers) advance(d time.Duration) { m.now = m.now.Add(d) }

// #303: a 35 ms timer whose goroutine wakes up before the one of a 5 ms timer set earlier still
// runs after it, and the late wake-up doesn't run the 5 ms timer again.
func TestTimerQueueRunsDueTimersInDeadlineOrderWhenWakeUpsAreLate(t *testing.T) {
	m := newManualTimers()
	var ran []string
	m.add(5*time.Millisecond, func() error { ran = append(ran, "5ms"); return nil })
	m.add(35*time.Millisecond, func() error { ran = append(ran, "35ms"); return nil })
	m.add(35*time.Millisecond, func() error { ran = append(ran, "35ms, set later"); return nil })

	m.advance(40 * time.Millisecond)
	m.wakeUps[1]() // the 35 ms timer wakes up first
	require.Empty(t, m.scheduler.runAll())
	require.Equal(t, []string{"5ms", "35ms", "35ms, set later"}, ran)

	m.wakeUps[0]() // the late wake-ups find nothing left to run
	m.wakeUps[2]()
	require.Empty(t, m.scheduler.runAll())
	require.Equal(t, []string{"5ms", "35ms", "35ms, set later"}, ran)
	require.Zero(t, m.len())
}

// A drain runs only the timers that were due when it started; the later ones wait for their own.
func TestTimerQueueLeavesTimersNotYetDue(t *testing.T) {
	m := newManualTimers()
	var ran []string
	m.add(5*time.Millisecond, func() error { ran = append(ran, "5ms"); return nil })
	m.add(50*time.Millisecond, func() error { ran = append(ran, "50ms"); return nil })

	m.advance(10 * time.Millisecond)
	m.wakeUps[0]()
	require.Empty(t, m.scheduler.runAll())
	require.Equal(t, []string{"5ms"}, ran)
	require.Equal(t, 1, m.len())

	m.advance(40 * time.Millisecond)
	m.wakeUps[1]()
	require.Empty(t, m.scheduler.runAll())
	require.Equal(t, []string{"5ms", "50ms"}, ran)
}

// #303: cancelling a timer after its goroutine woke up, but before the scheduler ran it (the VM
// was busy), still stops it: this is what lets a second debounce call drop the first one.
func TestTimerQueueCancelAfterWakeUpStillWins(t *testing.T) {
	m := newManualTimers()
	ran := 0
	cancel := m.add(time.Millisecond, func() error { ran++; return nil })

	m.advance(5 * time.Millisecond)
	m.wakeUps[0]() // the drain is queued behind the busy VM
	cancel()
	require.Empty(t, m.scheduler.runAll())
	require.Zero(t, ran)
	require.True(t, m.stopped[0])

	cancel() // twice is fine
	require.Zero(t, m.len())
}

// A callback can cancel a timer that is due in the same drain.
func TestTimerQueueCallbackCanCancelALaterDueTimer(t *testing.T) {
	m := newManualTimers()
	var ran []string
	var cancelSecond func()
	m.add(time.Millisecond, func() error { ran = append(ran, "first"); cancelSecond(); return nil })
	cancelSecond = m.add(2*time.Millisecond, func() error { ran = append(ran, "second"); return nil })

	m.advance(5 * time.Millisecond)
	m.wakeUps[0]()
	m.wakeUps[1]()
	require.Empty(t, m.scheduler.runAll())
	require.Equal(t, []string{"first"}, ran)
}

// A failing (or panicking) callback is reported once and doesn't stop the timers after it.
func TestTimerQueueFailingCallbackDoesNotStopTheOthers(t *testing.T) {
	m := newManualTimers()
	var ran []string
	boom := errors.New("boom")
	m.add(time.Millisecond, func() error { ran = append(ran, "fails"); return boom })
	m.add(2*time.Millisecond, func() error { ran = append(ran, "panics"); panic("panic in a timer") })
	m.add(3*time.Millisecond, func() error { ran = append(ran, "runs"); return nil })

	m.advance(5 * time.Millisecond)
	m.wakeUps[2]() // only one wake-up so far
	errs := runAllRecovering(m.scheduler)
	require.Equal(t, []string{"fails", "panics", "runs"}, ran)
	require.Equal(t, []error{boom, errPanicked}, errs)
}

var errPanicked = errors.New("panicked")

// runAllRecovering is runAll with the recover the real scheduler wraps every async job in.
func runAllRecovering(s *manualScheduler) []error {
	var errs []error
	for {
		s.mu.Lock()
		if len(s.jobs) == 0 {
			s.mu.Unlock()
			return errs
		}
		job := s.jobs[0]
		s.jobs = s.jobs[1:]
		s.mu.Unlock()
		func() {
			defer func() {
				if r := recover(); r != nil {
					errs = append(errs, errPanicked)
				}
			}()
			if err := job(); err != nil {
				errs = append(errs, err)
			}
		}()
	}
}

// clear (the context stopping) stops every pending timer; none of them runs.
func TestTimerQueueClearStopsEveryTimer(t *testing.T) {
	m := newManualTimers()
	ran := 0
	m.add(time.Millisecond, func() error { ran++; return nil })
	m.add(time.Hour, func() error { ran++; return nil })

	m.clear()
	m.advance(2 * time.Hour)
	m.wakeUps[0]()
	m.wakeUps[1]()
	require.Empty(t, m.scheduler.runAll())
	require.Zero(t, ran)
	require.Equal(t, []bool{true, true}, m.stopped)
}

// The real Go timers: callbacks run on the scheduler in deadline order. A deadline is the time
// the timer was set plus its delay, so on a slow machine (CI) where setting the three timers
// takes over a millisecond, the 3 ms timer set first can be due before the 2 ms one set last, and
// runs first, as in JavaScript. The expected order is the order of the deadlines the queue
// recorded (before, the test expected 1, 2, 3 and failed on a CI run with 1, 3, 2).
func TestTimerQueueWithRealTimers(t *testing.T) {
	s := &manualScheduler{}
	q := newTimerQueue(s)
	var mu sync.Mutex
	var ran []int
	deadlines := map[int]time.Time{}
	for _, d := range []int{3, 1, 2} {
		q.add(time.Duration(d)*time.Millisecond, func() error { mu.Lock(); ran = append(ran, d); mu.Unlock(); return nil })
		q.mu.Lock()
		for _, timer := range q.pending {
			if timer.id == q.nextID {
				deadlines[d] = timer.deadline
			}
		}
		q.mu.Unlock()
	}
	want := []int{3, 1, 2}
	slices.SortStableFunc(want, func(a, b int) int { return deadlines[a].Compare(deadlines[b]) })
	require.Eventually(t, func() bool {
		s.runAll()
		mu.Lock()
		defer mu.Unlock()
		return len(ran) == 3
	}, 5*time.Second, time.Millisecond)
	require.Equal(t, want, ran)
}

// Cancelling timers anywhere in the queue keeps the others in deadline order, and none of the
// cancelled ones runs.
func TestTimerQueueCancelManyKeepsTheOrder(t *testing.T) {
	m := newManualTimers()
	const n = 500
	var ran []int
	cancels := make([]func(), n)
	for i := range n {
		d := (i * 7919) % n
		cancels[i] = m.add(time.Duration(d)*time.Millisecond, func() error { ran = append(ran, d); return nil })
	}
	for i := 0; i < n; i += 3 {
		cancels[i]()
	}
	m.advance(time.Hour)
	require.NoError(t, m.drain())

	var want []int
	for i := range n {
		if i%3 != 0 {
			want = append(want, (i*7919)%n)
		}
	}
	slices.Sort(want)
	require.Equal(t, want, ran)
	require.Zero(t, m.len())
}

// BenchmarkTimerQueueDrain sets n timers that are all due and drains them in one go, as a plugin
// that set many timeouts and was then busy past their delays (#307 review: the queue scanned
// every pending timer for each one it ran, so draining took time quadratic in n).
func BenchmarkTimerQueueDrain(b *testing.B) {
	for _, n := range []int{1_000, 10_000, 50_000} {
		b.Run(fmt.Sprintf("timers=%d", n), func(b *testing.B) {
			for range b.N {
				b.StopTimer()
				m := newManualTimers()
				ran := 0
				for i := range n {
					// deadlines out of order, like timeouts set with different delays
					m.add(time.Duration((i*7919)%n)*time.Microsecond, func() error { ran++; return nil })
				}
				m.advance(time.Hour)
				b.StartTimer()
				if err := m.drain(); err != nil {
					b.Fatal(err)
				}
				if ran != n {
					b.Fatalf("ran %d of %d timers", ran, n)
				}
			}
		})
	}
}

// BenchmarkTimerQueueAddCancel is the debounce pattern: each call cancels the previous timer.
func BenchmarkTimerQueueAddCancel(b *testing.B) {
	m := newManualTimers()
	for range 10_000 {
		m.add(time.Hour, func() error { return nil })
	}
	b.ResetTimer()
	cancel := func() {}
	for i := range b.N {
		cancel()
		cancel = m.add(time.Duration(i%1000)*time.Millisecond, func() error { return nil })
	}
}

// #314: an interval runs every period, on the queue like the one-shot timers.
func TestTimerQueueIntervalRepeats(t *testing.T) {
	m := newManualTimers()
	ran := 0
	m.addInterval(10*time.Millisecond, func() error { ran++; return nil })

	for i := 1; i <= 3; i++ {
		m.advance(10 * time.Millisecond)
		m.wakeUps[len(m.wakeUps)-1]() // the Go timer armed for this period
		require.Empty(t, m.scheduler.runAll())
		require.Equal(t, i, ran)
		require.Equal(t, 1, m.len(), "the interval is queued again for its next period")
	}
	require.Len(t, m.wakeUps, 4, "one Go timer per period, no goroutine")
}

// #314: an interval cancelled inside its own callback never runs again, even when the drain of
// its next period was already queued behind the busy VM (the goroutine of the old interval had
// queued the next tick, and it ran after the cancel).
func TestTimerQueueIntervalCancelledInItsCallbackNeverRunsAgain(t *testing.T) {
	m := newManualTimers()
	ran := 0
	var cancel func()
	cancel = m.addInterval(10*time.Millisecond, func() error {
		ran++
		// the VM stays busy past the next period, whose wake-up queues a drain
		m.advance(15 * time.Millisecond)
		m.wakeUps[0]()
		cancel()
		return nil
	})

	m.advance(10 * time.Millisecond)
	m.wakeUps[0]()
	require.Empty(t, m.scheduler.runAll())
	m.advance(time.Hour)
	for _, wake := range m.wakeUps {
		wake()
	}
	require.Empty(t, m.scheduler.runAll())
	require.Equal(t, 1, ran)
	require.Zero(t, m.len())
	require.Len(t, m.wakeUps, 1, "a cancelled interval is not armed again")
}

// #314: a cancel after the interval's wake-up but before the drain ran (the VM was busy) still
// wins, as for a timeout.
func TestTimerQueueIntervalCancelAfterWakeUpStillWins(t *testing.T) {
	m := newManualTimers()
	ran := 0
	cancel := m.addInterval(10*time.Millisecond, func() error { ran++; return nil })

	m.advance(10 * time.Millisecond)
	m.wakeUps[0]()
	cancel()
	require.Empty(t, m.scheduler.runAll())
	require.Zero(t, ran)
	require.True(t, m.stopped[0])
	require.Zero(t, m.len())
}

// #314: intervals and timeouts share the queue, so they run in the order of their deadlines: a
// 100 ms interval and a 250 ms timeout run at 100, 200, 250, 300.
func TestTimerQueueIntervalAndTimeoutRunInDeadlineOrder(t *testing.T) {
	m := newManualTimers()
	var ran []string
	m.addInterval(100*time.Millisecond, func() error { ran = append(ran, "interval"); return nil })
	m.add(250*time.Millisecond, func() error { ran = append(ran, "timeout"); return nil })

	// Every Go timer fires late, all at once, at each step: only the deadlines decide the order.
	for _, step := range []time.Duration{100, 100, 50, 50} {
		m.advance(step * time.Millisecond)
		for _, wake := range m.wakeUps {
			wake()
		}
		require.Empty(t, m.scheduler.runAll())
	}
	require.Equal(t, []string{"interval", "interval", "timeout", "interval"}, ran)
}

// #314: when the VM was busy past several periods, the interval runs once (no burst of the
// missed periods) and its next period counts from then; a timeout due in between runs after it.
func TestTimerQueueIntervalSkipsPeriodsMissedWhileBusy(t *testing.T) {
	m := newManualTimers()
	var ran []string
	m.addInterval(10*time.Millisecond, func() error { ran = append(ran, "interval"); return nil })
	m.add(15*time.Millisecond, func() error { ran = append(ran, "timeout"); return nil })

	m.advance(55 * time.Millisecond)
	m.wakeUps[0]()
	require.Empty(t, m.scheduler.runAll())
	require.Equal(t, []string{"interval", "timeout"}, ran)

	m.advance(9 * time.Millisecond) // 64 ms: the next period ends at 65
	for _, wake := range m.wakeUps {
		wake()
	}
	require.Empty(t, m.scheduler.runAll())
	require.Equal(t, []string{"interval", "timeout"}, ran)
	m.advance(time.Millisecond)
	m.wakeUps[len(m.wakeUps)-1]()
	require.Empty(t, m.scheduler.runAll())
	require.Equal(t, []string{"interval", "timeout", "interval"}, ran)
}

// #314: a failing (or panicking) interval is reported and keeps running, as in JavaScript.
func TestTimerQueueFailingIntervalKeepsRunning(t *testing.T) {
	m := newManualTimers()
	ran := 0
	boom := errors.New("boom")
	m.addInterval(10*time.Millisecond, func() error {
		ran++
		if ran == 1 {
			return boom
		}
		panic("panic in an interval")
	})

	m.advance(10 * time.Millisecond)
	m.wakeUps[0]()
	require.Equal(t, []error{boom}, runAllRecovering(m.scheduler))
	m.advance(10 * time.Millisecond)
	m.wakeUps[len(m.wakeUps)-1]()
	require.Equal(t, []error{errPanicked}, runAllRecovering(m.scheduler))
	require.Equal(t, 2, ran)
	require.Equal(t, 1, m.len())
}

// #314: an interval of 0 (or less) waits at least a millisecond between runs: it never runs
// again in the same drain, which would never end.
func TestTimerQueueZeroIntervalDoesNotSpin(t *testing.T) {
	m := newManualTimers()
	ran := 0
	m.addInterval(0, func() error { ran++; return nil })

	m.advance(time.Millisecond)
	m.wakeUps[0]()
	require.Empty(t, m.scheduler.runAll())
	require.Equal(t, 1, ran)
}

// #314: clear (the plugin stopping) stops the intervals too, also one that is running: it is not
// armed again, and nothing added after clear is armed.
func TestTimerQueueClearStopsIntervals(t *testing.T) {
	m := newManualTimers()
	ran := 0
	m.addInterval(10*time.Millisecond, func() error { ran++; m.clear(); return nil })
	m.addInterval(time.Hour, func() error { ran++; return nil })

	m.advance(10 * time.Millisecond)
	m.wakeUps[0]()
	require.Empty(t, m.scheduler.runAll())
	require.Equal(t, 1, ran)
	require.Zero(t, m.len())
	require.Equal(t, []bool{false, true}, m.stopped)
	require.Len(t, m.wakeUps, 2, "the running interval is not armed again after clear")

	m.add(time.Millisecond, func() error { ran++; return nil })()
	m.addInterval(time.Millisecond, func() error { ran++; return nil })()
	require.Len(t, m.wakeUps, 2, "nothing is armed once the queue was cleared")
	require.Zero(t, m.len())
}
