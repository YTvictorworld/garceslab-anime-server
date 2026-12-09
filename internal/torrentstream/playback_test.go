package torrentstream

import (
	"seanime/internal/mediaplayers/mediaplayer"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestMediaPlayerCanBeReplacedWhileTheListenerRuns sets the media player several times, as each
// save of the settings does, while the listener of the previous one is running (#109). Under
// -race it fails if a listener reads the shared subscriber field that the next call replaces.
func TestMediaPlayerCanBeReplacedWhileTheListenerRuns(t *testing.T) {
	repo, env, _ := newTorrentstreamTestRepository(t)

	for range 3 {
		repo.SetMediaPlayerRepository(mediaplayer.NewRepository(&mediaplayer.NewRepositoryOptions{Logger: env.Logger()}))
		subscriber := repo.mediaPlayerRepositorySubscriber

		// The new listener is the one that gets this player's events.
		repo.shouldPreloadStream.Store(true)
		subscriber.EventCh <- mediaplayer.StreamingTrackingStartedEvent{}
		require.Eventually(t, func() bool {
			return !repo.shouldPreloadStream.Load() // the listener reset the flag (no settings)
		}, 5*time.Second, time.Millisecond)
	}
}
