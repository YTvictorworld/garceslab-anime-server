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

// Review of #336: a recovered panic of an old playlist checked that the playlist was still live,
// then stopped "the current playlist": a newer playlist started in between was stopped instead.
// The check and the stop are now one step under the manager lock, and compare the playlist itself.
func TestPanicOfAnOldPlaylistDoesNotStopANewerOne(t *testing.T) {
	h := newPlaylistTestWrapper(t)
	h.waitForClientSubscriber(t, "playlist-manager")

	broken := newStreamPlaylistEpisode(901, 1, "1")
	broken.Episode.BaseAnime = nil
	old := newPlaylistFixture("old", broken)
	h.persistPlaylist(t, old)
	newer := newPlaylistFixture("newer", newStreamPlaylistEpisode(902, 1, "1"))
	newer.DbId = old.DbId + 1000 // only compared, never read from the store
	options := newClientPlaylistOptions("web")

	started := make(chan struct{})
	// Between the old playlist's panic and its stop, the newer playlist starts.
	h.manager.beforePanicStop = func() {
		h.manager.startPlaylist(newer, options)
		close(started)
	}

	h.sendPlaylistClientEvent(t, "web", ClientEvent{Type: ClientEventStart, Payload: startPlaylistPayload{
		DbId:                    old.DbId,
		ClientId:                "web",
		LocalFilePlaybackMethod: ClientPlaybackMethodNativePlayer,
		StreamPlaybackMethod:    ClientPlaybackMethodNativePlayer,
	}})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the old playlist never panicked")
	}

	require.Never(t, func() bool {
		data, ok := h.manager.getPlaylistData()
		return !ok || data.playlist != newer
	}, 300*time.Millisecond, 5*time.Millisecond, "the old playlist's panic stopped the newer playlist")
	h.manager.StopPlaylist("done")
}

// Review of #336: once a replaced playlist's goroutine stopped resetting the state (it belonged to
// the newer playlist), nothing cleared the previous playlist's current episode when a new playlist
// started. The new playlist then looked for the episode after the old one in its own list, found
// none, and played nothing. Starting a playlist must start from a clean current episode and state.
func TestStartingAPlaylistOverAnotherPlaysItsFirstEpisode(t *testing.T) {
	h := newPlaylistTestWrapper(t)
	h.waitForClientSubscriber(t, "playlist-manager")

	first := newPlaylistFixture("first", newStreamPlaylistEpisode(951, 1, "1"), newStreamPlaylistEpisode(951, 2, "2"))
	h.persistPlaylist(t, first)
	h.sendPlaylistClientEvent(t, "web", ClientEvent{Type: ClientEventStart, Payload: startPlaylistPayload{
		DbId:                    first.DbId,
		ClientId:                "web",
		LocalFilePlaybackMethod: ClientPlaybackMethodNativePlayer,
		StreamPlaybackMethod:    ClientPlaybackMethodNativePlayer,
	}})
	require.Eventually(t, func() bool {
		ep := h.currentEpisode()
		return ep != nil && ep.Episode.BaseAnime.ID == 951
	}, 5*time.Second, time.Millisecond, "the first playlist never played")

	// The new start wins: it runs before the first playlist's goroutine sees its context end.
	second := newPlaylistFixture("second", newStreamPlaylistEpisode(952, 1, "1"))
	h.manager.startPlaylist(second, newClientPlaylistOptions("web"))

	require.Eventually(t, func() bool {
		ep := h.currentEpisode()
		return ep != nil && ep.Episode.BaseAnime.ID == 952
	}, 5*time.Second, time.Millisecond, "the new playlist did not play its first episode")
	h.manager.StopPlaylist("done")
}
