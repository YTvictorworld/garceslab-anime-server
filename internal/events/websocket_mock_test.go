package events

import (
	"sync"
	"testing"

	"seanime/internal/util"
)

// Garceslab Anime (#285): the fake websocket manager's MockSendClientEvent and
// UnsubscribeFromClientEvents can run at the same time (a test sends while a plugin unloads)
// without closing the channel during the send. It checked the closed flag, released the lock and
// sent: a data race under -race (and a send-on-closed panic that a recover hid).
func TestMockSendClientEventDuringUnsubscribeIsSafe(t *testing.T) {
	m := NewMockWSEventManager(util.NewLogger())
	for range 200 {
		sub := m.SubscribeToClientEvents("sub")
		go func() {
			for range sub.Channel {
			}
		}()
		var wg sync.WaitGroup
		wg.Go(func() { m.MockSendClientEvent(&WebsocketClientEvent{Type: "test"}) })
		wg.Go(func() { m.UnsubscribeFromClientEvents("sub") })
		wg.Wait()
	}
}
