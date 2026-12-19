// Package leakcheck helps tests check that code leaves no goroutine and no object behind.
//
// The checks poll with a deadline instead of sleeping a fixed time: a goroutine that is ending
// (or an object the garbage collector has not reached yet) gets the time it needs, and a test
// that leaks fails once the deadline passes, with the goroutines that are still running.
package leakcheck

import (
	"runtime"
	"runtime/pprof"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Timeout is how long Goroutines and Collected wait before they fail.
const Timeout = 10 * time.Second

// Baseline returns the number of running goroutines once it stops going down, so goroutines
// that earlier tests left ending are not counted.
func Baseline(tb testing.TB) int {
	tb.Helper()
	n := runtime.NumGoroutine()
	stable := 0
	deadline := time.Now().Add(Timeout)
	for stable < 5 && time.Now().Before(deadline) {
		runtime.GC()
		time.Sleep(20 * time.Millisecond)
		m := runtime.NumGoroutine()
		if m < n {
			n = m
			stable = 0
			continue
		}
		stable++
	}
	return n
}

// Goroutines waits until at most max goroutines are running. It fails the test with the running
// goroutines if that doesn't happen before Timeout, and returns the last count.
func Goroutines(tb testing.TB, max int) int {
	tb.Helper()
	deadline := time.Now().Add(Timeout)
	for {
		runtime.GC()
		n := runtime.NumGoroutine()
		if n <= max {
			return n
		}
		if time.Now().After(deadline) {
			tb.Errorf("%d goroutines still running, want at most %d:\n%s", n, max, dump())
			return n
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Collected waits until counter reaches want, collecting garbage in between. Count objects with
// runtime.AddCleanup(obj, func(*atomic.Int32) { counter.Add(1) }, counter). It fails the test if
// the counter doesn't get there before Timeout.
func Collected(tb testing.TB, counter *atomic.Int32, want int32) {
	tb.Helper()
	deadline := time.Now().Add(Timeout)
	for {
		runtime.GC()
		if counter.Load() >= want {
			return
		}
		if time.Now().After(deadline) {
			tb.Errorf("%d of %d objects freed; the others are still in use:\n%s", counter.Load(), want, dump())
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Track counts obj in counter once the garbage collector frees it (see Collected).
func Track[T any](obj *T, counter *atomic.Int32) {
	runtime.AddCleanup(obj, func(c *atomic.Int32) { c.Add(1) }, counter)
}

func dump() string {
	var b strings.Builder
	_ = pprof.Lookup("goroutine").WriteTo(&b, 1)
	return b.String()
}
