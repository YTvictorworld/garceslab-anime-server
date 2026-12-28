package videocore

import (
	"encoding/json"
	"testing"
	"time"

	"seanime/internal/events"
	"seanime/internal/player"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#386): the web player marks a completion the user unmarked during the
// playback with keepProgress, so the media core doesn't mark the episode watched again. The flag
// must reach the media core's CompletedEvent; a completion without it stays a normal one.
func TestVideoCompletedCarriesKeepProgress(t *testing.T) {
	for _, keep := range []bool{true, false} {
		vc, ws := newStatusTestVideoCore(t)
		sub := vc.Subscribe("keep-progress-test")

		raw, _ := json.Marshal(clientVideoCompletedPayload{CurrentTime: 1200, Duration: 1440, KeepProgress: keep})
		ws.MockSendClientEvent(&events.WebsocketClientEvent{
			ClientID: "socket-client",
			Type:     events.VideoCoreEventType,
			Payload:  ClientEvent{ClientId: "player-client", Type: PlayerEventVideoCompleted, Payload: raw},
		})

		var completed *VideoCompletedEvent
		deadline := time.After(5 * time.Second)
		for completed == nil {
			select {
			case ev := <-sub.Events():
				if c, ok := ev.(*VideoCompletedEvent); ok {
					completed = c
				}
			case <-deadline:
				t.Fatal("no video-completed event")
			}
		}
		require.Equal(t, keep, completed.KeepProgress)

		mapped, ok := (&Adapter{}).toEvent(completed).(*player.CompletedEvent)
		require.True(t, ok)
		require.Equal(t, keep, mapped.KeepProgress)
		require.Equal(t, 1200.0, mapped.CurrentTime)
	}
}
