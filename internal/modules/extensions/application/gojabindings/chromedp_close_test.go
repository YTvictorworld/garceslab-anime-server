package goja_bindings

import (
	"testing"
	"time"

	gojautil "seanime/internal/modules/extensions/application/gojautil"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#285): a browser result that arrives after the plugin is unloaded (Close) is
// dropped. It used to be sent on the closed response channel: a panic in the goroutine that had
// the result, which crashed the server.
func TestChromeDPResultAfterCloseIsDropped(t *testing.T) {
	c := NewChromeDP(goja.New())
	c.Close()

	require.NotPanics(t, func() { c.respond(func() {}) })
}

// A result waiting for room on a full response channel when Close runs is dropped too, instead of
// panicking once the channel is closed.
func TestChromeDPResultWaitingOnAFullChannelIsDroppedOnClose(t *testing.T) {
	c := NewChromeDP(goja.New())
	for range cap(c.responseCh) {
		c.respond(func() {})
	}

	panicked := make(chan any, 1)
	go func() {
		defer func() { panicked <- recover() }()
		c.respond(func() {}) // blocks: nobody reads the channel
	}()
	time.Sleep(20 * time.Millisecond) // let it block on the send
	c.Close()

	select {
	case r := <-panicked:
		require.Nil(t, r, "the waiting result panicked")
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting result is still blocked after Close")
	}
}

// With a scheduler, results run as scheduler jobs, and the ones that arrive (or are still queued)
// after Close are dropped.
func TestChromeDPWithSchedulerDropsResultsAfterClose(t *testing.T) {
	scheduler := gojautil.NewScheduler()
	t.Cleanup(scheduler.Stop)
	c := NewChromeDPWithScheduler(goja.New(), scheduler)

	ran := make(chan string, 3)
	c.respond(func() { ran <- "before close" })
	require.NoError(t, scheduler.Schedule(func() error { return nil }))

	// A result queued while the scheduler is busy, then Close before it runs.
	release := make(chan struct{})
	scheduler.ScheduleAsync(func() error { <-release; return nil })
	c.respond(func() { ran <- "queued before close" })
	c.Close()
	close(release)
	c.respond(func() { ran <- "after close" })
	require.NoError(t, scheduler.Schedule(func() error { return nil }))

	close(ran)
	var got []string
	for r := range ran {
		got = append(got, r)
	}
	require.Equal(t, []string{"before close"}, got)
}
