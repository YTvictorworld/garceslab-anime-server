package videocore

import (
	"encoding/json"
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

// newStatusTestVideoCore builds a video core playing "playback-1" for "player-client", with a
// status the status events update.
func newStatusTestVideoCore(t *testing.T) (*VideoCore, *events.MockWSEventManager) {
	t.Helper()
	logger := util.NewLogger()
	ws := events.NewMockWSEventManager(logger)
	vc := New(NewVideoCoreOptions{WsEventManager: ws, Logger: logger})
	t.Cleanup(vc.Shutdown)
	vc.setPlaybackState(newPlaybackState("playback-1"))
	// Set without notifying: no event is dispatched before the test sets its hooks.
	vc.playbackStatusMu.Lock()
	vc.playbackStatus = &PlaybackStatus{Id: "playback-1", ClientId: "player-client", Duration: 1440}
	vc.playbackStatusMu.Unlock()
	return vc, ws
}

// sendStatus sends a video-status event; payload nil sends `"payload": null`.
func sendStatus(ws *events.MockWSEventManager, payload *clientVideoStatusPayload) {
	event := ClientEvent{ClientId: "player-client", Type: PlayerEventVideoStatus}
	if payload != nil {
		raw, _ := json.Marshal(payload)
		event.Payload = raw
	}
	ws.MockSendClientEvent(&events.WebsocketClientEvent{ClientID: "socket-client", Type: events.VideoCoreEventType, Payload: event})
}

// requireStatusReaches fails unless the status can be read (playbackStatusMu is free) and reaches
// currentTime before the deadline.
func requireStatusReaches(t *testing.T, vc *VideoCore, currentTime float64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		read := make(chan float64, 1)
		go func() {
			status, _ := vc.GetPlaybackStatus()
			read <- status.CurrentTime
		}()
		select {
		case got := <-read:
			if got == currentTime {
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatal("reading the playback status blocked: the status lock was left held")
		}
		if time.Now().After(deadline) {
			t.Fatalf("the playback status never reached %v: the client event loop stopped", currentTime)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Review of #336: a client sending `"payload": null` on a status event made the status update
// dereference a nil payload while it held the status lock. The new recover kept the server up, but
// the lock stayed held: every later status read blocked and the client event loop jammed. The event
// must be ignored, and the loop and the status must keep working.
func TestNullStatusPayloadDoesNotJamThePlayer(t *testing.T) {
	vc, ws := newStatusTestVideoCore(t)

	sendStatus(ws, nil)
	sendStatus(ws, &clientVideoStatusPayload{CurrentTime: 42, Duration: 1440})
	requireStatusReaches(t, vc, 42)
}

// A panic inside a status update (under the status lock) while handling a client event: the loop
// must release the lock and handle the next event.
func TestPanicInsideAStatusUpdateReleasesTheLock(t *testing.T) {
	vc, ws := newStatusTestVideoCore(t)
	var calls atomic.Int32
	vc.statusUpdateHook = func() { // set before the first event: the loop reads it once one arrives
		if calls.Add(1) == 1 {
			panic("test: injected panic")
		}
	}

	sendStatus(ws, &clientVideoStatusPayload{CurrentTime: 10, Duration: 1440}) // panics
	sendStatus(ws, &clientVideoStatusPayload{CurrentTime: 42, Duration: 1440})
	requireStatusReaches(t, vc, 42)
}

// A panic while the dispatcher sends an event: it must go on with the next events.
func TestPanicInTheDispatcherKeepsItRunning(t *testing.T) {
	vc, ws := newStatusTestVideoCore(t)
	var calls atomic.Int32
	vc.dispatchHook = func(VideoEvent) { // set before the first event: the dispatcher reads it once one arrives
		if calls.Add(1) == 1 {
			panic("test: injected panic")
		}
	}
	sub := vc.Subscribe("test")
	t.Cleanup(func() { vc.Unsubscribe("test") })

	sendStatus(ws, &clientVideoStatusPayload{CurrentTime: 10, Duration: 1440}) // its status event panics in the dispatcher
	require.Eventually(t, func() bool { return calls.Load() >= 1 }, 5*time.Second, time.Millisecond)
	sendStatus(ws, &clientVideoStatusPayload{CurrentTime: 42, Duration: 1440})
	select {
	case event := <-sub.Events():
		status, ok := event.(*VideoStatusEvent)
		require.True(t, ok, "got %T", event)
		require.Equal(t, 42.0, status.CurrentTime)
	case <-time.After(5 * time.Second):
		t.Fatal("the dispatcher sent nothing after the panic")
	}
}
