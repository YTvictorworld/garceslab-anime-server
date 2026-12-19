package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"seanime/internal/core"
	"seanime/internal/events"

	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// An event sent right after a device connects must reach it (#292). The /events handler added the
// connection to the manager only after the upgrade answer had reached the client, so an event
// broadcast in between (for example the settings event of POST /start, sent as soon as the
// client's Dial returned) was lost. The hook stands for that delay: it sends an event after the
// upgrade, before the handler goes on. The client identity event must still come first.
func TestEventSentRightAfterConnectIsNotLost(t *testing.T) {
	logger := zerolog.Nop()
	app := &core.App{
		Config:               &core.Config{},
		Logger:               &logger,
		ClientIdentitySecret: "test-client-identity-secret",
	}
	app.WSEventManager = events.NewWSEventManager(&logger)
	h := &Handler{App: app}

	afterWebsocketUpgradeHook = func(string) {
		app.WSEventManager.SendEvent("settings", "right-after-connect")
	}
	t.Cleanup(func() { afterWebsocketUpgradeHook = nil })

	e := echo.New()
	e.GET("/events", func(c echo.Context) error {
		c.Set("Seanime-Client-Id", "device-1")
		return h.webSocketEventHandler(c)
	})
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)

	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/events", nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })

	var types []string
	_ = client.SetReadDeadline(time.Now().Add(3 * time.Second))
	for len(types) < 2 {
		_, msg, err := client.ReadMessage()
		if err != nil {
			t.Fatalf("events received before giving up: %v (want %s then settings): %v", types, events.ClientIdentity, err)
		}
		var event events.WSEvent
		require.NoError(t, json.Unmarshal(msg, &event))
		types = append(types, event.Type)
	}
	require.Equal(t, []string{events.ClientIdentity, "settings"}, types)
}
