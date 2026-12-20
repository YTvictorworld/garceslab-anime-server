package mediacore

import (
	"sync/atomic"
	"testing"
	"time"

	"seanime/internal/player"
	"seanime/internal/testutil/leakcheck"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// Regression tests (#336): a panic in one of the media core's goroutines took the whole server
// down, and a panic while the session lock was held would have frozen playback. The loops must
// log it and go on with the next event, with the lock free, and stop cleanly on Shutdown.

// A backend event panics while the session lock is held: the listener must release the lock and
// handle the next event (the next playback must still load).
func TestPanicHandlingAPlayerEventKeepsTheCoordinatorWorking(t *testing.T) {
	baseline := leakcheck.Baseline(t)
	backend := newMockBackend(player.TargetVideoCore)
	c := NewCoordinator(NewCoordinatorOptions{
		Logger:   new(zerolog.Nop()),
		Backends: map[player.Target]Backend{player.TargetVideoCore: backend},
	})
	var calls atomic.Int32
	// Set before the first event: the listener reads it once it receives one.
	c.backendEventHook = func(player.Event) {
		if calls.Add(1) == 1 {
			panic("test: injected panic")
		}
	}

	backend.eventsCh <- webPlayerLoadedEvent("playback-1", 1) // panics
	backend.eventsCh <- webPlayerLoadedEvent("playback-2", 2)
	require.Eventually(t, func() bool {
		state, ok := c.GetActivePlaybackState() // takes the lock the panic happened under
		return ok && state.PlaybackInfo.ID == "playback-2"
	}, 5*time.Second, time.Millisecond, "the coordinator stopped handling player events after the panic")

	shutdownCoordinator(t, c)
	leakcheck.Goroutines(t, baseline)
}

// An event callback panics: it must keep hearing the next events.
func TestPanicInAnEventCallbackKeepsItSubscribed(t *testing.T) {
	baseline := leakcheck.Baseline(t)
	backend := newMockBackend(player.TargetVideoCore)
	c := NewCoordinator(NewCoordinatorOptions{
		Logger:   new(zerolog.Nop()),
		Backends: map[player.Target]Backend{player.TargetVideoCore: backend},
	})
	var calls atomic.Int32
	cancel := c.RegisterEventCallback(func(player.Event) bool {
		if calls.Add(1) == 1 {
			panic("test: injected panic")
		}
		return true
	})
	defer cancel()

	backend.eventsCh <- webPlayerLoadedEvent("playback-1", 1)
	backend.eventsCh <- webPlayerLoadedEvent("playback-2", 2)
	require.Eventually(t, func() bool { return calls.Load() >= 2 }, 5*time.Second, time.Millisecond,
		"the callback heard nothing after its panic")

	shutdownCoordinator(t, c)
	leakcheck.Goroutines(t, baseline)
}
