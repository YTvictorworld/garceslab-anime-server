package webapi

import (
	"seanime/internal/events"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// The events a client sends over the websocket reach the listeners of the websocket event manager
// (the plugins' UI subscribes to them), as internal/handlers' HandleClientEvents passed them on.
func TestClientEventsReachTheWebsocketEventManagersListeners(t *testing.T) {
	logger := zerolog.Nop()
	ws := events.NewWSEventManager(&logger)
	sub := ws.SubscribeToClientEvents("plugin-ui")

	ClientEvents(ws)(&events.WebsocketClientEvent{ClientID: "c1", Type: "plugin", Payload: "hello"})

	select {
	case got := <-sub.Channel:
		require.Equal(t, "c1", got.ClientID)
		require.Equal(t, "hello", got.Payload)
	case <-time.After(3 * time.Second):
		t.Fatal("the client event never reached the listener")
	}

	// Without a websocket event manager nothing happens.
	require.NotPanics(t, func() { ClientEvents(nil)(&events.WebsocketClientEvent{Type: "plugin"}) })
}
