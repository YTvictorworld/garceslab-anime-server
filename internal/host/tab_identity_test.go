package host

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"seanime/internal/events"
	securitywebapi "seanime/internal/modules/security/webapi"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

// #397: with two tabs of one browser open, a player event for one tab reached both, because the
// browser's cookie gave every tab the same client id. Through the real middleware and /events:
// each tab gets its own client id, and an event sent to tab A's id reaches tab A only.
func TestAPlayerEventForOneTabDoesNotReachTheOtherTab(t *testing.T) {
	env := newProfilesTestEnv(t)
	server := httptest.NewServer(env.e)
	t.Cleanup(server.Close)
	srv := server.URL
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	browser := &http.Client{Jar: jar} // one browser: the cookie is shared by its tabs

	identity := func() (id, proof string) {
		req, err := http.NewRequest(http.MethodGet, srv+"/api/v1/status", nil)
		require.NoError(t, err)
		req.Header.Set(securitywebapi.ClientTabHeader, "1")
		res, err := browser.Do(req)
		require.NoError(t, err)
		_ = res.Body.Close()
		return res.Header.Get(clientIdHeaderName), res.Header.Get(clientIdProofHeaderName)
	}
	idA, proofA := identity()
	idB, proofB := identity()
	require.NotEmpty(t, idA)
	require.NotEqual(t, idA, idB, "two tabs are two devices")

	base, err := url.Parse(srv)
	require.NoError(t, err)
	cookieHeader := func() http.Header {
		h := http.Header{}
		for _, ck := range jar.Cookies(base) {
			h.Add("Cookie", ck.String())
		}
		return h
	}
	dial := func(id, proof string) *websocket.Conn {
		q := url.Values{"tab": {"1"}, "id": {id}, "proof": {proof}}
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv, "http")+"/events?"+q.Encode(), cookieHeader())
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		ev := readEvent(t, conn)
		require.Equal(t, events.ClientIdentity, ev.Type)
		payload, _ := ev.Payload.(map[string]any)
		require.Equal(t, id, payload["clientId"], "the websocket is the tab's")
		return conn
	}
	tabA, tabB := dial(idA, proofA), dial(idB, proofB)

	env.app.WSEventManager.SendEventTo(idA, string(events.NativePlayerEventType), "open-and-await A")
	env.app.WSEventManager.SendEventTo(idB, "marker", "for B")

	got := readEvent(t, tabA)
	require.Equal(t, string(events.NativePlayerEventType), got.Type)
	// The events of one connection arrive in order: B's first event after its identity must be
	// its own marker, not A's player event.
	got = readEvent(t, tabB)
	require.Equal(t, "marker", got.Type, "tab B got tab A's player event")
}

func readEvent(t *testing.T, conn *websocket.Conn) events.WSEvent {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, msg, err := conn.ReadMessage()
	require.NoError(t, err)
	var ev events.WSEvent
	require.NoError(t, json.Unmarshal(msg, &ev))
	return ev
}
