package playbackmanager

import (
	"errors"
	"seanime/internal/events"
	anime "seanime/internal/library/entries"
	"seanime/internal/mediaplayers/mediaplayer"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/testmocks"
	"seanime/internal/util"
	"testing"
	"time"

	"github.com/samber/mo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Characterization tests of the progress side of the playback manager (refactor step S-17c moves
// it to the library module; the desktop players it drives are parked later). They lock what it
// does today, right or wrong, with the fake platform and a test database.

func (h *playbackManagerTestWrapper) usePlatform(p *testmocks.FakePlatform) {
	h.platform = p
	h.playbackManager.platformRef = util.NewRef[platform.Platform](p)
}

// streamState puts the manager in the middle of a tracked stream of the given episode.
func (h *playbackManagerTestWrapper) streamState(media *anilist.BaseAnime, progressNumber int) {
	pm := h.playbackManager
	pm.currentPlaybackType = StreamPlayback
	pm.currentStreamMedia = mo.Some(media)
	pm.currentStreamEpisode = mo.Some(&anime.Episode{EpisodeNumber: progressNumber, ProgressNumber: progressNumber, AniDBEpisode: "2"})
	pm.currentStreamAniDbEpisode = mo.Some("2")
}

// The event names the playlist manager and the debrid stream switch on.
func TestProgressCharacterizationEventTypes(t *testing.T) {
	cases := map[PlaybackEvent]string{
		PlaybackStatusChangedEvent{}: "playback_status_changed",
		PlaybackErrorEvent{}:         "playback_error",
		VideoStartedEvent{}:          "video_started",
		VideoStoppedEvent{}:          "video_stopped",
		VideoCompletedEvent{}:        "video_completed",
		StreamStartedEvent{}:         "stream_started",
		StreamStoppedEvent{}:         "stream_stopped",
		StreamCompletedEvent{}:       "stream_completed",
		PlaybackStartingEvent{}:      "playback_starting",
	}
	for event, want := range cases {
		assert.Equal(t, want, event.Type())
	}
}

// The current media is the streamed one if any, else the media of the current list entry.
func TestProgressCharacterizationCurrentMedia(t *testing.T) {
	h := newPlaybackManagerTestWrapper(t)
	pm := h.playbackManager

	got, ok := pm.GetCurrentMedia()
	assert.False(t, ok)
	assert.Nil(t, got)

	listed := testmocks.NewBaseAnimeBuilder(1, "Listed").Build()
	pm.currentMediaListEntry = mo.Some(&anilist.AnimeListEntry{Media: listed})
	got, ok = pm.GetCurrentMedia()
	assert.True(t, ok)
	assert.Same(t, listed, got)

	streamed := testmocks.NewBaseAnimeBuilder(2, "Streamed").Build()
	pm.currentStreamMedia = mo.Some(streamed)
	got, ok = pm.GetCurrentMedia()
	assert.True(t, ok)
	assert.Same(t, streamed, got, "the stream wins")
}

// The pulled states are empty without a player status. With one, a missing piece of the current
// playback gives an empty state that still counts as found; the stream state names an unnamed
// file "Stream".
func TestProgressCharacterizationPulledStates(t *testing.T) {
	h := newPlaybackManagerTestWrapper(t)
	pm := h.playbackManager

	_, ok := pm.PullVideoState()
	assert.False(t, ok)
	_, ok = pm.PullStreamState()
	assert.False(t, ok)

	pm.currentMediaPlaybackStatus = &mediaplayer.PlaybackStatus{CompletionPercentage: 0.4}
	state, ok := pm.PullVideoState()
	assert.True(t, ok)
	assert.Equal(t, PlaybackState{}, state)
	state, ok = pm.PullStreamState()
	assert.True(t, ok)
	assert.Equal(t, PlaybackState{}, state)

	media := testmocks.NewBaseAnimeBuilder(201, "Dungeon Meshi").WithUserPreferredTitle("Dungeon Meshi").WithEpisodes(24).Build()
	h.streamState(media, 2)
	state, ok = pm.PullStreamState()
	assert.True(t, ok)
	assert.Equal(t, "Stream", state.Filename)
	assert.Equal(t, 2, state.EpisodeNumber)
	assert.Equal(t, "2", state.AniDbEpisode)
	assert.Equal(t, 201, state.MediaId)
	assert.Equal(t, 0.4, state.CompletionPercentage)
	assert.False(t, state.CanPlayNext)
}

// What a progress sync needs for each kind of playback, and the error when it's missing.
func TestProgressCharacterizationSyncNeedsAPlayback(t *testing.T) {
	h := newPlaybackManagerTestWrapper(t)
	pm := h.playbackManager

	assert.EqualError(t, pm.SyncCurrentProgress(), "unknown playback type")

	pm.currentPlaybackType = LocalFilePlayback
	assert.EqualError(t, pm.SyncCurrentProgress(), "no video is being watched")
	pm.currentPlaybackType = StreamPlayback
	assert.EqualError(t, pm.SyncCurrentProgress(), "no video is being watched")
	pm.currentPlaybackType = ManualTrackingPlayback
	assert.EqualError(t, pm.SyncCurrentProgress(), "no media file is being manually tracked")

	pm.currentManualTrackingState = mo.Some(&ManualTrackingState{MediaId: 0, EpisodeNumber: 3})
	assert.EqualError(t, pm.SyncCurrentProgress(), "media ID not found")

	assert.Empty(t, h.platform.UpdateEntryProgressCalls())
	assert.Zero(t, h.refreshCalls)
}

// A stream sync sends the episode's progress number and the media's episode total to the platform, then refreshes the collection twice (once in the update, once after). With a
// player status, the history gets the playback state of the episode marked "progress updated",
// and the web is told that state (regression test for #219: it used to store and send an empty
// state).
func TestProgressCharacterizationStreamSync(t *testing.T) {
	h := newPlaybackManagerTestWrapper(t)
	pm := h.playbackManager

	media := testmocks.NewBaseAnimeBuilder(301, "Synced").WithEpisodes(24).Build()
	h.streamState(media, 4)
	require.NoError(t, pm.SyncCurrentProgress())

	calls := h.platform.UpdateEntryProgressCalls()
	require.Len(t, calls, 1)
	assert.Equal(t, 301, calls[0].MediaID)
	assert.Equal(t, 4, calls[0].Progress)
	require.NotNil(t, calls[0].TotalEpisodes)
	assert.Equal(t, 24, *calls[0].TotalEpisodes)
	assert.Equal(t, 2, h.refreshCalls)
	assert.Empty(t, pm.historyMap, "no player status: nothing is stored")

	pm.currentMediaPlaybackStatus = &mediaplayer.PlaybackStatus{Filename: "ep4.mkv", CompletionPercentage: 0.95}
	require.NoError(t, pm.SyncCurrentProgress())
	stored := pm.historyMap["ep4.mkv"]
	assert.True(t, stored.ProgressUpdated)
	assert.Equal(t, 4, stored.EpisodeNumber)
	assert.Equal(t, 301, stored.MediaId)
	assert.Equal(t, "ep4.mkv", stored.Filename)
	assert.Equal(t, 0.95, stored.CompletionPercentage)
	require.Equal(t, 1, h.wsEventManager.count(events.PlaybackManagerProgressUpdated))
	h.wsEventManager.mu.Lock()
	last := h.wsEventManager.events[len(h.wsEventManager.events)-1]
	h.wsEventManager.mu.Unlock()
	assert.Equal(t, stored, last.Payload)
}

// A platform failure is reported as ErrProgressUpdateAnilist, with no refresh and nothing stored.
func TestProgressCharacterizationSyncPlatformError(t *testing.T) {
	h := newPlaybackManagerTestWrapper(t)
	h.usePlatform(testmocks.NewFakePlatformBuilder().WithUpdateEntryProgressError(errors.New("offline")).Build())
	pm := h.playbackManager

	h.streamState(testmocks.NewBaseAnimeBuilder(302, "Fails").WithEpisodes(12).Build(), 1)
	pm.currentMediaPlaybackStatus = &mediaplayer.PlaybackStatus{Filename: "ep1.mkv"}
	assert.ErrorIs(t, pm.SyncCurrentProgress(), ErrProgressUpdateAnilist)
	assert.Zero(t, h.refreshCalls)
	assert.Empty(t, pm.historyMap)
}

// The automatic sync at the end of a video: nothing when "auto update progress" is off; for a
// stream, nothing when the list already has this episode or a later one; otherwise the update,
// with a "progress updated" event, or an error toast when it fails.
func TestProgressCharacterizationAutoSync(t *testing.T) {
	media := testmocks.NewBaseAnimeBuilder(303, "Auto").WithEpisodes(12).Build()

	t.Run("switched off", func(t *testing.T) {
		h := newPlaybackManagerTestWrapper(t)
		h.streamState(media, 3)
		ps := &PlaybackState{}
		h.playbackManager.autoSyncCurrentProgress(ps)
		assert.Empty(t, h.platform.UpdateEntryProgressCalls())
		assert.False(t, ps.ProgressUpdated)
	})

	t.Run("list already ahead", func(t *testing.T) {
		h := newPlaybackManagerTestWrapper(t)
		h.seedAutoUpdateProgress(t, true)
		h.streamState(media, 3)
		h.playbackManager.currentMediaListEntry = mo.Some(&anilist.AnimeListEntry{Media: media, Progress: new(3)})
		h.playbackManager.autoSyncCurrentProgress(&PlaybackState{})
		assert.Empty(t, h.platform.UpdateEntryProgressCalls())
	})

	t.Run("not in the list", func(t *testing.T) {
		h := newPlaybackManagerTestWrapper(t)
		h.seedAutoUpdateProgress(t, true)
		h.streamState(media, 3)
		ps := &PlaybackState{}
		h.playbackManager.autoSyncCurrentProgress(ps)
		require.Len(t, h.platform.UpdateEntryProgressCalls(), 1)
		assert.True(t, ps.ProgressUpdated)
		assert.Equal(t, 1, h.wsEventManager.count(events.PlaybackManagerProgressUpdated))
	})

	t.Run("update fails", func(t *testing.T) {
		h := newPlaybackManagerTestWrapper(t)
		h.seedAutoUpdateProgress(t, true)
		h.usePlatform(testmocks.NewFakePlatformBuilder().WithUpdateEntryProgressError(errors.New("offline")).Build())
		h.streamState(media, 3)
		ps := &PlaybackState{ProgressUpdated: true}
		h.playbackManager.autoSyncCurrentProgress(ps)
		assert.False(t, ps.ProgressUpdated)
		assert.Equal(t, 1, h.wsEventManager.count(events.ErrorToast))
	})

	t.Run("stream without episode", func(t *testing.T) {
		h := newPlaybackManagerTestWrapper(t)
		h.seedAutoUpdateProgress(t, true)
		h.playbackManager.currentPlaybackType = StreamPlayback
		h.playbackManager.autoSyncCurrentProgress(&PlaybackState{})
		assert.Empty(t, h.platform.UpdateEntryProgressCalls())
	})

	t.Run("local file without list entry", func(t *testing.T) {
		h := newPlaybackManagerTestWrapper(t)
		h.seedAutoUpdateProgress(t, true)
		h.playbackManager.currentPlaybackType = LocalFilePlayback
		h.playbackManager.autoSyncCurrentProgress(&PlaybackState{})
		assert.Empty(t, h.platform.UpdateEntryProgressCalls())
	})
}

// Manual tracking of a media that isn't in the list fetches it from the platform (progress 0);
// a media the platform doesn't know is "media not found"; a collection error is returned as is.
// Cancelling when nothing is tracked does nothing.
func TestProgressCharacterizationManualTrackingLookup(t *testing.T) {
	h := newPlaybackManagerTestWrapper(t)
	pm := h.playbackManager
	assert.NotPanics(t, pm.CancelManualProgressTracking)

	err := pm.StartManualProgressTracking(&StartManualProgressTrackingOptions{MediaId: 404, EpisodeNumber: 1})
	assert.EqualError(t, err, "media not found")
	assert.Equal(t, 1, h.platform.AnimeCalls(404))
	assert.True(t, pm.currentManualTrackingState.IsAbsent())

	h.usePlatform(testmocks.NewFakePlatformBuilder().WithAnimeCollectionError(errors.New("no list")).Build())
	assert.EqualError(t, pm.StartManualProgressTracking(&StartManualProgressTrackingOptions{MediaId: 1, EpisodeNumber: 1}), "no list")

	media := testmocks.NewBaseAnimeBuilder(505, "Elsewhere").WithUserPreferredTitle("Elsewhere").WithEpisodes(10).Build()
	h.usePlatform(testmocks.NewFakePlatformBuilder().WithAnimeCollection(&anilist.AnimeCollection{}).WithAnime(media).Build())
	require.NoError(t, pm.StartManualProgressTracking(&StartManualProgressTrackingOptions{MediaId: 505, EpisodeNumber: 2}))
	// Wait for the first state: the tracking goroutine sets its cancel function before sending it.
	require.Eventually(t, func() bool {
		return h.wsEventManager.count(events.PlaybackManagerManualTrackingPlaybackState) > 0
	}, time.Second, 10*time.Millisecond)
	state := pm.currentManualTrackingState.MustGet()
	assert.Equal(t, ManualTrackingState{EpisodeNumber: 2, MediaId: 505, CurrentProgress: 0, TotalEpisodes: 10}, *state)
	assert.Equal(t, 1, h.platform.AnimeCalls(505))

	pm.CancelManualProgressTracking()
	pm.manualTrackingWg.Wait()
	assert.Equal(t, 1, h.wsEventManager.count(events.PlaybackManagerManualTrackingStopped))
	assert.True(t, pm.currentManualTrackingState.IsAbsent())
}
