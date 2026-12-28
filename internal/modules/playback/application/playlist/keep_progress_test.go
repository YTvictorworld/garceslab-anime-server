package playlist

import (
	"testing"
	"time"

	"seanime/internal/player"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#386): an episode the user marked unwatched in the web player still completes
// for the global playlist (it moves on to the next episode), but its list progress isn't updated:
// the completion carries KeepProgress.
func TestPlaylistManagerKeepProgressCompletionAdvancesWithoutProgress(t *testing.T) {
	h := newPlaylistTestWrapper(t)
	episodeOne := newStreamPlaylistEpisode(721, 5, "5")
	episodeTwo := newStreamPlaylistEpisode(721, 6, "6")
	playlist := newPlaylistFixture("queue", episodeOne, episodeTwo)
	h.manager.clientId = "web"
	h.persistPlaylist(t, playlist)
	h.manager.startPlaylist(playlist, newClientPlaylistOptions("web"))
	h.wsEventManager.waitForPlayEpisode(t, episodeOne)
	h.sendNativeLoadedSequence(t, "web", episodeOne)
	require.Eventually(t, func() bool {
		return h.manager.playerType.Load() == NativePlayer && h.manager.state.Load() == StateStarted
	}, playlistTestDeadline, 5*time.Millisecond)

	h.backend.send(&player.CompletedEvent{BaseEvent: h.backend.base("web"), CurrentTime: 1200, Duration: 1200, KeepProgress: true})
	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateCompleted && episodeOne.IsCompleted
	}, playlistTestDeadline, 5*time.Millisecond)

	h.backend.send(&player.EndedEvent{BaseEvent: h.backend.base("web"), AutoNext: false})
	h.wsEventManager.waitForPlayEpisode(t, episodeTwo)

	require.Never(t, func() bool {
		return len(h.platform.UpdateEntryProgressCalls()) > 0
	}, 300*time.Millisecond, 10*time.Millisecond, "the unmarked episode's progress must not be written")

	h.manager.StopPlaylist("done")
}
