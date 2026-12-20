package playlist

import (
	"time"
	"testing"

	"seanime/internal/modules/playback/infrastructure/mediacore"
	"seanime/internal/testutil/leakcheck"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#342): the media core closes its subscribers when the server shuts down. The
// playlist's event goroutine received from the closed channel again and again, a busy loop at
// full CPU that never ended while the process stayed alive (the auto-update cleanup). It now
// stops the playlist and ends. Before the fix its goroutine never reached its end.
func TestPlaylistManagerStopsWhenTheMediaCoreCloses(t *testing.T) {
	h := newPlaylistTestWrapper(t)
	h.manager.clientId = "web"
	a := newPlaylistFixture("closing", newStreamPlaylistEpisode(791, 1, "1"), newStreamPlaylistEpisode(791, 2, "2"))
	h.persistPlaylist(t, a)
	points := newPausePoints(t, h.manager)
	listenerDone := points.add(pauseListenerDone, a, false)

	base := leakcheck.Baseline(t)
	h.manager.startPlaylist(a, newClientPlaylistOptions("web"))
	h.wsEventManager.waitForPlayEpisode(t, a.Episodes[0])
	h.sendNativeLoadedSequenceFor(t, "web", "closing-1", a.Episodes[0])
	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateStarted
	}, playlistTestDeadline, 5*time.Millisecond)

	core, ok := h.manager.mediacoreCoordinator.(*mediacore.Coordinator)
	require.True(t, ok)
	shutdownMediacore(t, core)

	listenerDone.wait(t, "the end of the playlist's event goroutine after the media core closed")
	require.False(t, h.hasPlaylist(), "the playlist is still current after the media core closed")
	leakcheck.Goroutines(t, base)
}
