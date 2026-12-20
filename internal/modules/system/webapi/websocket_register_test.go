package webapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"seanime/internal/core"
	"seanime/internal/events"
	"seanime/internal/host/legacyapp"
	"seanime/internal/modules/profiles/contracts/sessions"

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
	h := NewHandler(Deps{App: legacyapp.New(app), Security: noSecurity{}, Profiles: noProfileHooks{}})

	h.afterWebsocketUpgradeHook = func(string) {
		app.WSEventManager.SendEvent("settings", "right-after-connect")
	}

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

// fakeViewers records the viewer session calls of the /events handler.
type fakeViewers struct {
	sessions.Registry
	mu           sync.Mutex
	disconnected []string
}

func (f *fakeViewers) ClientConnected(string) {}

func (f *fakeViewers) ClientDisconnected(clientID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disconnected = append(f.disconnected, clientID)
}

func (f *fakeViewers) disconnects() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.disconnected...)
}

// A connection is registered before its upgrade, so its id counts as open in the meantime. When
// another connection of the same client closes then, its disconnect leaves the viewer session to
// the new one; if the new one's upgrade fails, the session's disconnect grace must still start
// (#294 review). Before, nothing ever released that client's viewer session.
func TestFailedUpgradeStartsTheViewerDisconnectGrace(t *testing.T) {
	logger := zerolog.Nop()
	viewers := &fakeViewers{}
	app := &core.App{
		Config:               &core.Config{},
		Logger:               &logger,
		ClientIdentitySecret: "test-client-identity-secret",
		ProfilesRuntime:      &core.ProfilesRuntime{Viewers: viewers},
	}
	app.WSEventManager = events.NewWSEventManager(&logger)
	h := NewHandler(Deps{App: legacyapp.New(app), Security: noSecurity{}, Profiles: noProfileHooks{}})

	handlerDone := make(chan string, 4)
	e := echo.New()
	e.GET("/events", func(c echo.Context) error {
		c.Set("Seanime-Client-Id", "device-1")
		err := h.webSocketEventHandler(c)
		handlerDone <- c.Request().Header.Get("X-Test-Conn")
		return err
	})
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)

	// The first connection of device-1 is open.
	header := http.Header{}
	header.Set("X-Test-Conn", "first")
	first, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/events", header)
	require.NoError(t, err)
	t.Cleanup(func() { _ = first.Close() })
	_ = first.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, _, err = first.ReadMessage() // its identity event: the handler is past the upgrade
	require.NoError(t, err)

	// A second connection of device-1 is registered; before its upgrade, the first one closes.
	var calls atomic.Int32
	h.beforeWebsocketUpgradeHook = func(string) {
		if calls.Add(1) != 1 {
			return
		}
		_ = first.Close()
		select {
		case conn := <-handlerDone:
			require.Equal(t, "first", conn)
		case <-time.After(5 * time.Second):
			t.Error("the first connection's handler never ended")
		}
	}

	// Its upgrade fails (a plain GET, not a websocket handshake).
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/events", nil)
	require.NoError(t, err)
	req.Header.Set("X-Test-Conn", "second")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, "second", <-handlerDone)

	require.Empty(t, app.WSEventManager.GetClientIds())
	require.Equal(t, []string{"device-1"}, viewers.disconnects(), "the viewer session of device-1 was never released")
}
