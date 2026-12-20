package videocore

import (
	"sync/atomic"
	"testing"
	"time"

	"seanime/internal/events"
	"seanime/internal/testutil/leakcheck"
	"seanime/internal/util"

	"github.com/stretchr/testify/require"
)

// Regression test (#336): a panic in an event callback ended its goroutine and took the whole
// server down. The callback must miss only that event and keep hearing the next ones; once
// cancelled, its goroutine ends.
func TestPanicInAnEventCallbackKeepsItSubscribed(t *testing.T) {
	logger := util.NewLogger()
	ws := events.NewMockWSEventManager(logger)
	vc := New(NewVideoCoreOptions{WsEventManager: ws, Logger: logger})
	t.Cleanup(vc.Shutdown)
	// Counted after the video core's own goroutines (they live as long as it does).
	baseline := leakcheck.Baseline(t)

	var calls atomic.Int32
	cancel := vc.RegisterEventCallback(func(VideoEvent) bool {
		if calls.Add(1) == 1 {
			panic("test: injected panic")
		}
		return true
	})
	terminated := &events.WebsocketClientEvent{
		ClientID: "socket-client",
		Type:     events.VideoCoreEventType,
		Payload:  ClientEvent{ClientId: "player-client", Type: PlayerEventVideoTerminated},
	}
	ws.MockSendClientEvent(terminated) // the callback panics on it
	require.Eventually(t, func() bool { return calls.Load() == 1 }, 5*time.Second, time.Millisecond)
	ws.MockSendClientEvent(terminated)
	require.Eventually(t, func() bool { return calls.Load() == 2 }, 5*time.Second, time.Millisecond,
		"the callback heard nothing after its panic")

	cancel()
	leakcheck.Goroutines(t, baseline)
}
