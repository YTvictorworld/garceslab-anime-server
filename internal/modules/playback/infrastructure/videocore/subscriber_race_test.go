package videocore

import (
	"fmt"
	"testing"
)

// Found while testing #336: the dispatcher checked that a subscriber was open, then sent to its
// channel, while Unsubscribe closed that channel in between: a data race, and a "send on closed
// channel" panic now and then. Sending and closing are now exclusive. Run with -race.
func TestUnsubscribeWhileTheDispatcherSendsDoesNotRace(t *testing.T) {
	vc, _ := newStatusTestVideoCore(t)
	stop := make(chan struct{})
	pushed := make(chan struct{})
	go func() {
		defer close(pushed)
		for {
			select {
			case <-stop:
				return
			default:
				vc.PushEvent(&VideoStatusEvent{CurrentTime: 1, Duration: 1440})
			}
		}
	}()
	for i := 0; i < 300; i++ {
		id := fmt.Sprintf("subscriber-%d", i)
		vc.Subscribe(id)
		vc.Unsubscribe(id)
	}
	close(stop)
	<-pushed
}
