package playbackmanager

import (
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/testmocks"
	"seanime/internal/util"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Regression tests for the manual tracking lifecycle: the cancel function used to be set inside
// the tracking goroutine, without a lock, so a stop right after a start was lost (the goroutine
// then sent a state every 3 s forever) and the race detector flagged every read of that function.

func newManualTrackingTestWrapper(t *testing.T) *playbackManagerTestWrapper {
	t.Helper()
	h := newPlaybackManagerTestWrapper(t)
	media := testmocks.NewBaseAnimeBuilder(909, "Orb").WithUserPreferredTitle("Orb").WithEpisodes(25).Build()
	entry := &anilist.AnimeListEntry{Media: media, Progress: new(4)}
	h.platform = testmocks.NewFakePlatformBuilder().WithAnimeCollection(newAnimeCollection(media, entry, anilist.MediaListStatusCurrent)).Build()
	h.playbackManager.platformRef = util.NewRef[platform.Platform](h.platform)
	return h
}

func startManualTracking(t *testing.T, h *playbackManagerTestWrapper, episode int) {
	t.Helper()
	require.NoError(t, h.playbackManager.StartManualProgressTracking(&StartManualProgressTrackingOptions{MediaId: 909, EpisodeNumber: episode}))
}

// requireManualTrackingStopped fails the test when a tracking goroutine is still running. The
// wait is shorter than the 3 s between two states, so a goroutine stuck in its pause fails too.
func requireManualTrackingStopped(t *testing.T, h *playbackManagerTestWrapper) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		h.playbackManager.manualTrackingWg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the manual tracking goroutine is still running after the stop")
	}
}

// A stop right after the start stops the tracking at once.
func TestManualTrackingStopRightAfterStart(t *testing.T) {
	h := newManualTrackingTestWrapper(t)

	startManualTracking(t, h, 5)
	h.playbackManager.CancelManualProgressTracking()

	requireManualTrackingStopped(t, h)
	require.Equal(t, 1, h.wsEventManager.count(events.PlaybackManagerManualTrackingStopped))
	require.True(t, h.playbackManager.currentManualTrackingState.IsAbsent())
}

// A second start right after the first one stops the first tracking before starting its own, so
// only one runs; the stop then ends it.
func TestManualTrackingRestartStopsThePreviousOne(t *testing.T) {
	h := newManualTrackingTestWrapper(t)

	startManualTracking(t, h, 5)
	startManualTracking(t, h, 6)
	require.Equal(t, 1, h.wsEventManager.count(events.PlaybackManagerManualTrackingStopped), "the first tracking stopped")
	require.Equal(t, 6, h.playbackManager.currentManualTrackingState.MustGet().EpisodeNumber)

	h.playbackManager.CancelManualProgressTracking()
	requireManualTrackingStopped(t, h)
	require.Equal(t, 2, h.wsEventManager.count(events.PlaybackManagerManualTrackingStopped))
}

// Syncing the progress of the tracked episode ends the tracking, also when the sync comes from
// another goroutine (another request) right after the start.
func TestManualTrackingStoppedBySyncFromAnotherGoroutine(t *testing.T) {
	h := newManualTrackingTestWrapper(t)

	startManualTracking(t, h, 5)
	var wg sync.WaitGroup
	wg.Add(1)
	var syncErr error
	go func() {
		defer wg.Done()
		syncErr = h.playbackManager.SyncCurrentProgress()
	}()
	wg.Wait()
	require.NoError(t, syncErr)

	requireManualTrackingStopped(t, h)
	require.Equal(t, 1, h.wsEventManager.count(events.PlaybackManagerManualTrackingStopped))
	require.Len(t, h.platform.UpdateEntryProgressCalls(), 1)
}
