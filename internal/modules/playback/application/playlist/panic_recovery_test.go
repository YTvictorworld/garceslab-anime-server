package playlist

import (
	"testing"
	"time"

	"seanime/internal/events"
	"seanime/internal/testutil/leakcheck"

	"github.com/stretchr/testify/require"
)

// Regression test (#336): a playlist entry nobody expected (here, an episode saved without its
// anime) made the goroutine that plays the first episode panic, which took the whole server down.
// The playlist must stop with an error toast, its goroutines must end, and the playlist events
// must still be handled.
func TestPanicStartingAPlaylistStopsItWithAnError(t *testing.T) {
	h := newPlaylistTestWrapper(t)
	h.waitForClientSubscriber(t, "playlist-manager")
	// Counted after the manager's own goroutines (they live as long as it does).
	baseline := leakcheck.Baseline(t)

	broken := newStreamPlaylistEpisode(801, 1, "1")
	broken.Episode.BaseAnime = nil
	playlist := newPlaylistFixture("broken", broken)
	h.persistPlaylist(t, playlist)

	h.sendPlaylistClientEvent(t, "web", ClientEvent{Type: ClientEventStart, Payload: startPlaylistPayload{
		DbId:                    playlist.DbId,
		ClientId:                "web",
		LocalFilePlaybackMethod: ClientPlaybackMethodNativePlayer,
		StreamPlaybackMethod:    ClientPlaybackMethodNativePlayer,
	}})

	require.Eventually(t, func() bool {
		for _, eventType := range h.wsEventManager.eventTypesForClient("web") {
			if eventType == events.ErrorToast {
				return true
			}
		}
		return false
	}, 5*time.Second, time.Millisecond, "the playlist was not stopped with an error")
	require.Equal(t, panicMessage, h.wsEventManager.lastDirectedEvent(t, events.ErrorToast).payload)
	require.Eventually(t, func() bool { return !h.hasPlaylist() }, 5*time.Second, time.Millisecond)
	require.False(t, h.manager.isStartingPlaylist.Load())

	// The playlist events are still handled.
	h.sendPlaylistClientEvent(t, "web", ClientEvent{Type: ClientEventCurrentPlaylist})
	h.wsEventManager.waitForPlaylistServerEvent(t, ServerEventCurrentPlaylist)

	leakcheck.Goroutines(t, baseline)
}
