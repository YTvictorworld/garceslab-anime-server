package events

import (
	"fmt"
	"sync"
	"testing"

	"github.com/rs/zerolog"
)

// A websocket that connects or disconnects while an event is sent: AddConn and RemoveConn
// changed the connection list without the lock that the senders hold. Regression test for that
// data race (found by the extension routes' characterization test, S-18b): run with -race.
func TestConnectionsChangeWhileEventsAreSent(t *testing.T) {
	logger := zerolog.Nop()
	m := NewWSEventManager(&logger)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 200 {
			id := fmt.Sprintf("client-%d", i)
			m.AddConn(id, nil, "web")
			m.RemoveConn(id)
		}
	}()
	go func() {
		defer wg.Done()
		for range 200 {
			// Nobody has this id, so nothing is written to the (nil) connections.
			m.SendEventTo("nobody", "test", nil, true)
			_ = m.GetClientIds()
			_ = m.GetClientPlatform("client-1")
		}
	}()
	wg.Wait()

	if ids := m.GetClientIds(); len(ids) != 0 {
		t.Fatalf("connections left: %v", ids)
	}
}
