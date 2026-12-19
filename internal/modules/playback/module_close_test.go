package playback

import (
	"seanime/internal/modules/playback/infrastructure/mediacore"
	"seanime/internal/player"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// eventBackend is a media core backend that only sends the events the test gives it.
type eventBackend struct{ events chan player.Event }

func (b *eventBackend) Target() player.Target                           { return player.TargetVideoCore }
func (b *eventBackend) OpenAndAwait(string, string)                     {}
func (b *eventBackend) AbortOpen(string, string)                        {}
func (b *eventBackend) Watch(string, *player.PlaybackInfo)              {}
func (b *eventBackend) Error(string, error)                             {}
func (b *eventBackend) Execute(player.SessionKey, player.Command) error { return nil }
func (b *eventBackend) Terminate(player.SessionKey)                     {}
func (b *eventBackend) Events() <-chan player.Event                     { return b.events }
func (b *eventBackend) Close() error                                    { return nil }
func (b *eventBackend) PullStatus() (player.PlaybackStatus, bool) {
	return player.PlaybackStatus{}, false
}
func (b *eventBackend) GetPlaylist() (*player.PlaylistState, bool) { return nil, false }
func (b *eventBackend) GetSkipData() (*player.SkipData, bool)      { return nil, false }

// A stuck event callback must not hang the server's shutdown (or its restart for an update):
// Close gives up after shutdownTimeout (#279).
func TestModuleCloseDoesNotHangOnStuckCallback(t *testing.T) {
	backend := &eventBackend{events: make(chan player.Event, 1)}
	coordinator := mediacore.NewCoordinator(mediacore.NewCoordinatorOptions{
		Logger:   new(zerolog.Nop()),
		Backends: map[player.Target]mediacore.Backend{player.TargetVideoCore: backend},
	})
	stuck := make(chan struct{})
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	coordinator.RegisterEventCallback(func(player.Event) bool {
		close(stuck)
		<-release
		return false
	})
	backend.events <- &player.PlaybackLoadedEvent{BaseEvent: player.BaseEvent{Session: player.SessionKey{
		Target: player.TargetVideoCore, ClientID: "client-1", PlaybackID: "play-1",
	}}}
	select {
	case <-stuck:
	case <-time.After(5 * time.Second):
		t.Fatal("the callback never got the event")
	}

	m := &Module{coordinator: coordinator, shutdownTimeout: 50 * time.Millisecond}
	closed := make(chan error, 1)
	go func() { closed <- m.Close() }()
	select {
	case err := <-closed:
		require.Error(t, err, "Close should report that it gave up")
	case <-time.After(5 * time.Second):
		t.Fatal("Close hangs on a stuck event callback")
	}
}
