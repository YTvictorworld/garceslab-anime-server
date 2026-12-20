package events

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"seanime/internal/testutil/leakcheck"

	"github.com/gorilla/websocket"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// wsTestServer upgrades every request and hands the server side of the websocket to the test.
type wsTestServer struct {
	srv   *httptest.Server
	conns chan *websocket.Conn
}

func newWSTestServer(t *testing.T) *wsTestServer {
	t.Helper()
	s := &wsTestServer{conns: make(chan *websocket.Conn, 8)}
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		s.conns <- ws
	}))
	t.Cleanup(s.srv.Close)
	return s
}

// dial opens a client websocket and returns it with the server side of the same connection.
func (s *wsTestServer) dial(t *testing.T) (client *websocket.Conn, server *websocket.Conn) {
	t.Helper()
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(s.srv.URL, "http"), nil)
	require.NoError(t, err)
	select {
	case server = <-s.conns:
	case <-time.After(5 * time.Second):
		t.Fatal("the server side of the websocket never arrived")
	}
	return client, server
}

// A client that stops reading must not delay the events of the other clients nor the
// connections that come and go (#275). The events were written to every connection while the
// manager lock was held and without a write deadline: once the stuck client's socket buffers
// were full, every send, AddConn and RemoveConn waited for it forever.
func TestStuckClientDoesNotDelayOthers(t *testing.T) {
	baseline := leakcheck.Baseline(t)

	logger := zerolog.Nop()
	m := NewWSEventManager(&logger)
	// Short enough to drop the stuck client quickly, long enough that the healthy client (whose
	// reader shares a loaded CI machine running -race) is never dropped: with 200 ms it was, on
	// one CPU, after a write of a big event waited for it.
	m.testWriteTimeout = 2 * time.Second
	s := newWSTestServer(t)

	stuckClient, stuckServer := s.dial(t) // never reads
	okClient, okServer := s.dial(t)
	m.AddConn("stuck", stuckServer, "web")
	m.AddConn("ok", okServer, "web")

	// The healthy client reads everything it gets.
	const events = 200
	received := make(chan int, events)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			_, msg, err := okClient.ReadMessage()
			if err != nil {
				return
			}
			// Only the small "seq" events are decoded, so the reader keeps up.
			if !bytes.HasPrefix(msg, []byte(`{"type":"seq"`)) {
				continue
			}
			var event struct {
				Payload int `json:"payload"`
			}
			if json.Unmarshal(msg, &event) == nil {
				received <- event.Payload
			}
		}
	}()

	// Big events fill the stuck client's socket buffers quickly.
	big := strings.Repeat("x", 64<<10)
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		for i := range events {
			m.SendEvent("big", big)
			m.SendEventTo("ok", "seq", i)
		}
		// Connecting and leaving still works.
		m.AddConn("late", nil, "web")
		m.RemoveConn("late")
	}()
	select {
	case <-sent:
	case <-time.After(5 * time.Second):
		_ = stuckServer.Close() // unblock the stuck write so the test can end
		t.Fatal("sending events (or connecting) waited for the client that stopped reading")
	}

	// The healthy client got every event, in order.
	for want := range events {
		select {
		case got := <-received:
			require.Equal(t, want, got, "events arrived out of order")
		case <-time.After(10 * time.Second):
			t.Fatalf("the healthy client got only %d of %d events", want, events)
		}
	}

	// The stuck client is dropped and its websocket closed.
	require.Eventually(t, func() bool {
		for _, id := range m.GetClientIds() {
			if id == "stuck" {
				return false
			}
		}
		return true
	}, 10*time.Second, 10*time.Millisecond, "the client that stopped reading was not dropped")
	require.Equal(t, []string{"ok"}, m.GetClientIds())

	// Disconnecting the rest leaves no writer behind.
	m.RemoveConn("ok")
	_ = okServer.Close()
	_ = okClient.Close()
	_ = stuckClient.Close()
	<-readDone
	s.srv.Close()
	leakcheck.Goroutines(t, baseline)
}

// Events sent to a registered connection before its websocket is open wait in its queue, behind
// its first event, and are written in order once it starts (#292).
func TestRegisteredConnKeepsEarlyEventsInOrder(t *testing.T) {
	logger := zerolog.Nop()
	m := NewWSEventManager(&logger)
	s := newWSTestServer(t)
	client, server := s.dial(t)
	defer client.Close()

	conn := m.RegisterConn("early", "web", WSEvent{Type: "identity", Payload: "me"})
	m.SendEvent("broadcast", 1)
	m.SendEventTo("early", "direct", 2)
	m.SendEventTo("someone-else", "direct", 3)
	m.StartConn(conn, server)
	defer m.RemoveWSConn(conn)

	var got []string
	_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
	for range 3 {
		_, msg, err := client.ReadMessage()
		require.NoError(t, err)
		var event WSEvent
		require.NoError(t, json.Unmarshal(msg, &event))
		got = append(got, fmt.Sprintf("%s:%v", event.Type, event.Payload))
	}
	require.Equal(t, []string{"identity:me", "broadcast:1", "direct:2"}, got)
}

// Clients that connect and leave leave no writer goroutine behind.
func TestConnectionsLeaveNoWriterBehind(t *testing.T) {
	baseline := leakcheck.Baseline(t)
	logger := zerolog.Nop()
	m := NewWSEventManager(&logger)
	s := newWSTestServer(t)

	var wg sync.WaitGroup
	for i := range 20 {
		client, server := s.dial(t)
		id := fmt.Sprintf("client-%d", i)
		m.AddConn(id, server, "web")
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				if _, _, err := client.ReadMessage(); err != nil {
					return
				}
			}
		}()
		m.SendEvent("hello", i)
		m.RemoveConn(id)
		_ = server.Close()
		_ = client.Close()
	}
	wg.Wait()
	require.Empty(t, m.GetClientIds())
	s.srv.Close()
	leakcheck.Goroutines(t, baseline)
}
