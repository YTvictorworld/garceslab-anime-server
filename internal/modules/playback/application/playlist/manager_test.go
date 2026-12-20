package playlist

import (
	"context"
	"encoding/json"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/events"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/modules/library/application/continuity"
	"seanime/internal/modules/library/infrastructure/playlists"
	"seanime/internal/modules/playback/infrastructure/mediacore"
	"seanime/internal/player"
	"seanime/internal/releases/localfile"
	"seanime/internal/testmocks"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"sync"
	"testing"
	"time"

	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

func TestPlaylistManagerSendCurrentPlaylistToClient(t *testing.T) {
	t.Run("no playlist sends nil playlist", func(t *testing.T) {
		// this keeps the UI bootstrap path honest when nothing is playing yet.
		h := newPlaylistTestWrapper(t)
		h.manager.clientId = "web"

		h.manager.sendCurrentPlaylistToClient()

		event := h.wsEventManager.lastPlaylistServerEvent(t, ServerEventCurrentPlaylist)
		payload := decodeCurrentPlaylistPayload(t, event)
		require.Nil(t, payload.Playlist)
		require.Nil(t, payload.PlaylistEpisode)
	})

	t.Run("active playlist sends playlist and episode", func(t *testing.T) {
		// once a playlist is active, the client should receive both the queue and the selected episode.
		h := newPlaylistTestWrapper(t)
		h.manager.clientId = "web"
		episodeOne := newStreamPlaylistEpisode(101, 1, "1")
		playlist := newPlaylistFixture("queue", episodeOne)
		h.manager.currentPlaylistData = mo.Some(&playlistData{
			playlist: playlist,
			options:  newClientPlaylistOptions("web"),
		})
		h.manager.currentEpisode = mo.Some(episodeOne)

		h.manager.sendCurrentPlaylistToClient()

		event := h.wsEventManager.lastPlaylistServerEvent(t, ServerEventCurrentPlaylist)
		payload := decodeCurrentPlaylistPayload(t, event)
		require.NotNil(t, payload.Playlist)
		require.Equal(t, playlist.Name, payload.Playlist.Name)
		require.Len(t, payload.Playlist.Episodes, 1)
		require.NotNil(t, payload.PlaylistEpisode)
		require.Equal(t, episodeOne.Episode.BaseAnime.ID, payload.PlaylistEpisode.Episode.BaseAnime.ID)
		require.Equal(t, episodeOne.Episode.AniDBEpisode, payload.PlaylistEpisode.Episode.AniDBEpisode)
	})
}

func TestPlaylistManagerPlayEpisodeNextWithoutCurrentEpisode(t *testing.T) {
	// calling next with no current episode should pick the first incomplete entry instead of hanging on the mutex.
	h := newPlaylistTestWrapper(t)
	h.manager.clientId = "web"
	episodeOne := newStreamPlaylistEpisode(201, 1, "1")
	episodeTwo := newStreamPlaylistEpisode(201, 2, "2")
	playlist := newPlaylistFixture("queue", episodeOne, episodeTwo)
	h.manager.currentPlaylistData = mo.Some(&playlistData{
		playlist: playlist,
		options:  newClientPlaylistOptions("web"),
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		h.manager.PlayEpisode("next", false)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("PlayEpisode(next) deadlocked without a current episode")
	}

	require.NotNil(t, h.currentEpisode())
	require.Same(t, episodeOne, h.currentEpisode())

	event := h.wsEventManager.lastPlaylistServerEvent(t, ServerEventPlayEpisode)
	payload, ok := event.Payload.(playEpisodePayload)
	require.True(t, ok)
	require.Same(t, episodeOne, payload.PlaylistEpisode)
}

func TestPlaylistManagerPlayEpisodePrevious(t *testing.T) {
	// previous should switch back to the earlier entry and notify the client with that episode.
	h := newPlaylistTestWrapper(t)
	h.manager.clientId = "web"
	episodeOne := newStreamPlaylistEpisode(301, 1, "1")
	episodeTwo := newStreamPlaylistEpisode(301, 2, "2")
	playlist := newPlaylistFixture("queue", episodeOne, episodeTwo)
	h.manager.currentPlaylistData = mo.Some(&playlistData{
		playlist: playlist,
		options:  newClientPlaylistOptions("web"),
	})
	h.manager.currentEpisode = mo.Some(episodeTwo)

	h.manager.PlayEpisode("previous", false)

	require.NotNil(t, h.currentEpisode())
	require.Same(t, episodeOne, h.currentEpisode())

	event := h.wsEventManager.lastPlaylistServerEvent(t, ServerEventPlayEpisode)
	payload, ok := event.Payload.(playEpisodePayload)
	require.True(t, ok)
	require.Same(t, episodeOne, payload.PlaylistEpisode)
}

func TestPlaylistManagerPlayEpisodeWithoutMediaPlayer(t *testing.T) {
	// regression for issue #10: playEpisode cancelled the desktop media player before every episode, and
	// without a media player repository (no media player settings) that panicked with a nil pointer. The
	// desktop media players are parked now (internal/parked/mediaplayers): the playlist keeps going and
	// the client still gets the episode to play.
	for _, tc := range []struct {
		name    string
		which   string
		current *int
	}{
		{name: "next without current episode", which: "next"},
		{name: "next", which: "next", current: new(0)},
		{name: "previous", which: "previous", current: new(1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newPlaylistTestWrapper(t)
			h.manager.clientId = "web"
			episodes := []*anime.PlaylistEpisode{
				newStreamPlaylistEpisode(251, 1, "1"),
				newStreamPlaylistEpisode(251, 2, "2"),
			}
			h.manager.currentPlaylistData = mo.Some(&playlistData{
				playlist: newPlaylistFixture("queue", episodes...),
				options:  newClientPlaylistOptions("web"),
			})
			want := episodes[0]
			if tc.current != nil {
				h.manager.currentEpisode = mo.Some(episodes[*tc.current])
				if tc.which == "next" {
					want = episodes[*tc.current+1]
				} else {
					want = episodes[*tc.current-1]
				}
			}

			require.NotPanics(t, func() { h.manager.PlayEpisode(tc.which, false) })

			require.Same(t, want, h.currentEpisode())
			event := h.wsEventManager.lastPlaylistServerEvent(t, ServerEventPlayEpisode)
			payload, ok := event.Payload.(playEpisodePayload)
			require.True(t, ok)
			require.Same(t, want, payload.PlaylistEpisode)
		})
	}
}

func TestPlaylistManagerDesktopMediaPlayerIsParked(t *testing.T) {
	// a local file with the desktop media player ("default") used to play on the server's computer; the
	// desktop media players are parked, so the playlist stops with the parked error instead.
	h := newPlaylistTestWrapper(t)
	h.manager.clientId = "web"
	episode := newStreamPlaylistEpisode(261, 1, "1")
	episode.Episode.LocalFile = &localfile.LocalFile{Path: "/library/episode 1.mkv", Name: "episode 1.mkv"}
	options := newClientPlaylistOptions("web")
	options.LocalFilePlaybackMethod = ClientPlaybackMethodDefault
	h.manager.currentPlaylistData = mo.Some(&playlistData{
		playlist: newPlaylistFixture("queue", episode),
		options:  options,
	})

	require.NotPanics(t, func() { h.manager.PlayEpisode("next", false) })

	toast := h.wsEventManager.lastDirectedEvent(t, events.ErrorToast)
	require.Equal(t, "Desktop media players: this feature is parked in Garceslab Anime", toast.payload)
	require.False(t, h.hasPlaylist())
	_, sent := h.wsEventManager.tryLastPlaylistServerEvent(ServerEventPlayEpisode)
	require.False(t, sent, "the episode isn't sent to the client to play")
}

func TestPlaylistManagerNakamaEpisodeIsParked(t *testing.T) {
	// an episode from a Nakama host's library (a playlist saved before Nakama was parked) used to be
	// streamed from the host; Nakama is parked, so the playlist stops with the parked error instead.
	h := newPlaylistTestWrapper(t)
	h.manager.clientId = "web"
	episode := newStreamPlaylistEpisode(262, 1, "1")
	episode.Episode.LocalFile = &localfile.LocalFile{Path: "/host/episode 1.mkv", Name: "episode 1.mkv"}
	episode.IsNakama = true
	episode.WatchType = anime.WatchTypeNakama
	h.manager.currentPlaylistData = mo.Some(&playlistData{
		playlist: newPlaylistFixture("queue", episode),
		options:  newClientPlaylistOptions("web"),
	})

	require.NotPanics(t, func() { h.manager.PlayEpisode("next", false) })

	toast := h.wsEventManager.lastDirectedEvent(t, events.ErrorToast)
	require.Equal(t, "Nakama: this feature is parked in Garceslab Anime", toast.payload)
	require.False(t, h.hasPlaylist())
	_, sent := h.wsEventManager.tryLastPlaylistServerEvent(ServerEventPlayEpisode)
	require.False(t, sent, "the episode isn't sent to the client to play")
}

func TestPlaylistManagerMarkCurrentAsCompletedPersistsAndUpdatesProgress(t *testing.T) {
	// completing an episode should update both the stored playlist and the AniList progress bridge.
	h := newPlaylistTestWrapper(t)
	h.manager.clientId = "web"
	episodeOne := newStreamPlaylistEpisode(401, 4, "4")
	playlist := newPlaylistFixture("queue", episodeOne)
	h.persistPlaylist(t, playlist)
	h.manager.currentPlaylistData = mo.Some(&playlistData{
		playlist: playlist,
		options:  newClientPlaylistOptions("web"),
	})
	h.manager.currentEpisode = mo.Some(episodeOne)

	h.manager.markCurrentAsCompleted()

	require.True(t, episodeOne.IsCompleted)
	require.Eventually(t, func() bool {
		calls := h.platform.UpdateEntryProgressCalls()
		if len(calls) != 1 {
			return false
		}
		storedPlaylist, err := playlists.GetPlaylist(h.database, playlist.DbId)
		if err != nil || len(storedPlaylist.Episodes) != 1 {
			return false
		}
		return storedPlaylist.Episodes[0].IsCompleted
	}, time.Second, 10*time.Millisecond)

	calls := h.platform.UpdateEntryProgressCalls()
	require.Len(t, calls, 1)
	require.Equal(t, 401, calls[0].MediaID)
	require.Equal(t, 4, calls[0].Progress)
	require.NotNil(t, calls[0].TotalEpisodes)
	require.Equal(t, 12, *calls[0].TotalEpisodes)
}

func TestPlaylistManagerStopPlaylistDeletesCompletedPlaylistAndResetsState(t *testing.T) {
	// stopping an already-finished playlist should clear in-memory state and remove the stored queue.
	h := newPlaylistTestWrapper(t)
	h.manager.clientId = "web"
	episodeOne := newStreamPlaylistEpisode(501, 1, "1")
	episodeOne.IsCompleted = true
	playlist := newPlaylistFixture("queue", episodeOne)
	h.persistPlaylist(t, playlist)
	var canceled bool
	h.manager.currentPlaylistData = mo.Some(&playlistData{
		playlist: playlist,
		options:  newClientPlaylistOptions("web"),
	})
	h.manager.currentEpisode = mo.Some(episodeOne)
	h.manager.cancel = func() {
		canceled = true
	}

	h.manager.StopPlaylist("done")

	require.True(t, canceled)
	require.False(t, h.hasPlaylist())
	require.Nil(t, h.currentEpisode())
	require.Nil(t, h.manager.cancel)
	// StopPlaylist deletes the stored playlist from a goroutine. Under -race on a busy machine the
	// SQLite delete alone took 1.5 s once, so allow more than the 1 s used before; Eventually
	// returns as soon as the row is gone.
	require.Eventually(t, func() bool {
		_, err := playlists.GetPlaylist(h.database, playlist.DbId)
		return err != nil
	}, 10*time.Second, 10*time.Millisecond)

	require.Contains(t, h.wsEventManager.eventTypesForClient("web"), events.InvalidateQueries)
	require.Contains(t, h.wsEventManager.eventTypesForClient("web"), events.InfoToast)
	invalidatePayload := h.wsEventManager.lastDirectedEvent(t, events.InvalidateQueries).payload
	queries, ok := invalidatePayload.([]string)
	require.True(t, ok)
	require.Equal(t, []string{events.GetPlaylistsEndpoint}, queries)
}

func TestPlaylistManagerListenToEventsStartsPlaylistAndServesCurrentPlaylist(t *testing.T) {
	// the common client flow is start playlist first, then ask for the current queue state.
	h := newPlaylistTestWrapper(t)
	episodeOne := newStreamPlaylistEpisode(601, 1, "1")
	episodeTwo := newStreamPlaylistEpisode(601, 2, "2")
	playlist := newPlaylistFixture("queue", episodeOne, episodeTwo)
	h.persistPlaylist(t, playlist)

	h.sendPlaylistClientEvent(t, "web", ClientEvent{Type: ClientEventStart, Payload: startPlaylistPayload{
		DbId:                    playlist.DbId,
		ClientId:                "web",
		LocalFilePlaybackMethod: ClientPlaybackMethodNativePlayer,
		StreamPlaybackMethod:    ClientPlaybackMethodNativePlayer,
	}})

	require.Eventually(t, func() bool {
		return h.currentEpisode() != nil && h.currentEpisode().Episode.AniDBEpisode == "1"
	}, time.Second, 10*time.Millisecond)

	playEvent := h.wsEventManager.waitForPlaylistServerEvent(t, ServerEventPlayEpisode)
	playPayload, ok := playEvent.Payload.(playEpisodePayload)
	require.True(t, ok)
	require.Equal(t, episodeOne.Episode.BaseAnime.ID, playPayload.PlaylistEpisode.Episode.BaseAnime.ID)
	require.Equal(t, episodeOne.Episode.AniDBEpisode, playPayload.PlaylistEpisode.Episode.AniDBEpisode)

	h.sendPlaylistClientEvent(t, "web", ClientEvent{Type: ClientEventCurrentPlaylist})

	currentEvent := h.wsEventManager.waitForPlaylistServerEvent(t, ServerEventCurrentPlaylist)
	currentPayload := decodeCurrentPlaylistPayload(t, currentEvent)
	require.NotNil(t, currentPayload.Playlist)
	require.Equal(t, playlist.Name, currentPayload.Playlist.Name)
	require.NotNil(t, currentPayload.PlaylistEpisode)
	require.Equal(t, episodeOne.Episode.AniDBEpisode, currentPayload.PlaylistEpisode.Episode.AniDBEpisode)

	h.manager.StopPlaylist("done")
}

func TestPlaylistManagerNativeLifecycleAdvancesToNextEpisode(t *testing.T) {
	// the normal native-player loop is: load metadata, complete the episode, then move to the next one on ended.
	h := newPlaylistTestWrapper(t)
	episodeOne := newStreamPlaylistEpisode(701, 1, "1")
	episodeTwo := newStreamPlaylistEpisode(701, 2, "2")
	playlist := newPlaylistFixture("queue", episodeOne, episodeTwo)
	h.manager.clientId = "web"
	h.persistPlaylist(t, playlist)
	h.manager.startPlaylist(playlist, newClientPlaylistOptions("web"))

	// #304: wait for the "play episode" event itself. The current episode changes first and the
	// event is sent right after (the same order a client sees), so the event can still be missing
	// when the current episode is already the new one.
	h.wsEventManager.waitForPlayEpisode(t, episodeOne)

	h.sendNativeLoadedSequence(t, "web", episodeOne)

	require.Eventually(t, func() bool {
		return h.manager.playerType.Load() == NativePlayer && h.manager.state.Load() == StateStarted
	}, playlistTestDeadline, 5*time.Millisecond)

	h.backend.send(&player.CompletedEvent{BaseEvent: h.backend.base("web"), CurrentTime: 1200, Duration: 1200})

	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateCompleted && episodeOne.IsCompleted
	}, playlistTestDeadline, 5*time.Millisecond)

	h.backend.send(&player.EndedEvent{BaseEvent: h.backend.base("web"), AutoNext: false})

	h.wsEventManager.waitForPlayEpisode(t, episodeTwo)
	require.Same(t, episodeTwo, h.currentEpisode())
	require.True(t, episodeOne.IsCompleted)

	h.manager.StopPlaylist("done")
}

// #304: an episode that ends while the playlist is still finishing loading it (here: its "play
// episode" event isn't sent yet) still moves on to the next episode once that load is done. The
// manager used to drop the request to play the next episode while another load was running, so
// the playlist stayed on the episode that ended.
func TestPlaylistManagerEpisodeEndedWhileItsLoadIsFinishingStillAdvances(t *testing.T) {
	h := newPlaylistTestWrapper(t)
	episodeOne := newStreamPlaylistEpisode(711, 1, "1")
	episodeTwo := newStreamPlaylistEpisode(711, 2, "2")
	playlist := newPlaylistFixture("queue", episodeOne, episodeTwo)
	h.manager.clientId = "web"
	h.persistPlaylist(t, playlist)

	// Hold the first "play episode" event: the load of episode 1 stays unfinished.
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseLoad := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseLoad)
	var held sync.Once
	h.wsEventManager.beforeSend = func(eventType string, payload interface{}) {
		if event, ok := payload.(ServerEvent); ok && eventType == string(events.PlaylistEvent) && event.Type == ServerEventPlayEpisode {
			held.Do(func() { <-release })
		}
	}

	h.manager.startPlaylist(playlist, newClientPlaylistOptions("web"))
	require.Eventually(t, func() bool {
		return h.currentEpisode() == episodeOne
	}, playlistTestDeadline, 5*time.Millisecond)

	h.sendNativeLoadedSequence(t, "web", episodeOne)
	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateStarted
	}, playlistTestDeadline, 5*time.Millisecond)
	h.backend.send(&player.CompletedEvent{BaseEvent: h.backend.base("web"), CurrentTime: 1200, Duration: 1200})
	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateCompleted
	}, playlistTestDeadline, 5*time.Millisecond)

	h.backend.send(&player.EndedEvent{BaseEvent: h.backend.base("web"), AutoNext: false})
	// The fixed manager waits for the load with the episode still "completed"; the old one dropped
	// the request at once and went idle. Give the old one time to show it (this wait passing early
	// is the bug; with the fix it simply runs out).
	idleEarly := waitFor(500*time.Millisecond, func() bool { return h.manager.state.Load() != StateCompleted })

	releaseLoad()
	h.wsEventManager.waitForPlayEpisode(t, episodeTwo)
	require.Same(t, episodeTwo, h.currentEpisode())
	require.False(t, idleEarly, "the playlist went idle before the load it waited for had finished")

	h.manager.StopPlaylist("done")
}

// #307 review: an episode end reported while the playlist is still starting (no episode is
// current yet: the start's first event is held here) must not advance anything. Once the start
// plays episode 1, the playlist stays on it; the first fix treated that end as a playlist start
// and moved on to episode 2, skipping episode 1.
func TestPlaylistManagerEpisodeEndedBeforeAnyEpisodeIsCurrentDoesNotSkipTheFirst(t *testing.T) {
	h := newPlaylistTestWrapper(t)
	episodeOne := newStreamPlaylistEpisode(721, 1, "1")
	episodeTwo := newStreamPlaylistEpisode(721, 2, "2")
	playlist := newPlaylistFixture("queue", episodeOne, episodeTwo)
	h.manager.clientId = "web"
	h.persistPlaylist(t, playlist)

	// Hold the start's first "playing episode" event: no episode is current yet.
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseStart := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseStart)
	held := make(chan struct{})
	var holdOnce sync.Once
	h.wsEventManager.beforeSend = func(eventType string, payload interface{}) {
		if event, ok := payload.(ServerEvent); ok && eventType == string(events.PlaylistEvent) && event.Type == ServerEventPlayingEpisode {
			holdOnce.Do(func() { close(held); <-release })
		}
	}

	h.manager.startPlaylist(playlist, newClientPlaylistOptions("web"))
	select {
	case <-held:
	case <-time.After(playlistTestDeadline):
		t.Fatal("the playlist start never sent its first event")
	}
	require.Nil(t, h.currentEpisode())

	// A player session reports loaded, completed and ended while the start is held.
	h.sendNativeLoadedSequence(t, "web", episodeOne)
	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateStarted
	}, playlistTestDeadline, 5*time.Millisecond)
	h.backend.send(&player.CompletedEvent{BaseEvent: h.backend.base("web"), CurrentTime: 1200, Duration: 1200})
	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateCompleted
	}, playlistTestDeadline, 5*time.Millisecond)
	h.backend.send(&player.EndedEvent{BaseEvent: h.backend.base("web"), AutoNext: false})
	// The end is handled (the listener goes idle after it) before the start goes on: released
	// earlier, the start could make episode 1 current first, and that end would then be a real end
	// of episode 1. The first fix never got here: it waited for the held start.
	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateIdle
	}, playlistTestDeadline, 5*time.Millisecond, "the end reported before the start waited for the start")

	releaseStart()
	h.wsEventManager.waitForPlayEpisode(t, episodeOne)

	// The listener handles player events in order: once this later event is handled, the end was too.
	h.backend.send(&player.LoadedMetadataEvent{BaseEvent: h.backend.base("web"), CurrentTime: 0, Duration: 1200})
	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateStarted
	}, playlistTestDeadline, 5*time.Millisecond)

	require.Same(t, episodeOne, h.currentEpisode(), "the end reported before the start moved the playlist on")
	require.False(t, episodeOne.IsCompleted)

	h.manager.StopPlaylist("done")
}

// #314: the user presses "next" while episode 1 is still playing, and only then does episode 1's
// player session report "completed" and "ended" (the end reached the server after the user's
// request). Those reports belong to episode 1: they must not mark episode 2 as watched nor move
// the playlist on from episode 2 to episode 3. The playlist used to apply them to whatever episode
// was current when they arrived, so it skipped episode 2.
func TestPlaylistManagerLateEndOfThePreviousEpisodeDoesNotSkipTheNext(t *testing.T) {
	h := newPlaylistTestWrapper(t)
	episodeOne := newStreamPlaylistEpisode(731, 1, "1")
	episodeTwo := newStreamPlaylistEpisode(731, 2, "2")
	episodeThree := newStreamPlaylistEpisode(731, 3, "3")
	playlist := newPlaylistFixture("queue", episodeOne, episodeTwo, episodeThree)
	h.manager.clientId = "web"
	h.persistPlaylist(t, playlist)
	h.manager.startPlaylist(playlist, newClientPlaylistOptions("web"))
	h.wsEventManager.waitForPlayEpisode(t, episodeOne)

	h.sendNativeLoadedSequenceFor(t, "web", "playback-1", episodeOne)
	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateStarted
	}, playlistTestDeadline, 5*time.Millisecond)

	// The user moves on to episode 2.
	h.manager.PlayEpisode("next", false)
	h.wsEventManager.waitForPlayEpisode(t, episodeTwo)

	// Episode 1's session reports its end late. Wait until the media core passed it on before
	// episode 2's session starts: from then on it drops episode 1's events itself.
	late := player.BaseEvent{Session: player.SessionKey{Target: player.TargetVideoCore, ClientID: "web", PlaybackID: "playback-1"}}
	passedOn := h.waitForDispatch(t, func(ev player.Event) bool {
		ended, ok := ev.(*player.EndedEvent)
		return ok && ended.Session == late.Session
	})
	h.backend.send(&player.CompletedEvent{BaseEvent: late, CurrentTime: 1200, Duration: 1200})
	h.backend.send(&player.EndedEvent{BaseEvent: late, AutoNext: false})
	passedOn()

	// Episode 2's session loads; the playlist handles player events in order, so once it is
	// started the late reports were handled too.
	h.sendNativeLoadedSequenceFor(t, "web", "playback-2", episodeTwo)
	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateStarted
	}, playlistTestDeadline, 5*time.Millisecond)

	require.Same(t, episodeTwo, h.currentEpisode(), "the late end of episode 1 moved the playlist on")
	require.False(t, episodeTwo.IsCompleted, "the late end of episode 1 marked episode 2 as watched")
	_, played := h.wsEventManager.findPlayEpisode(episodeThree)
	require.False(t, played, "the late end of episode 1 played episode 3")

	h.manager.StopPlaylist("done")
}

// #314: the end of an episode reported by its own session still moves the playlist on after the
// user reopened that same episode in a new session (it ends there, not in the first one).
func TestPlaylistManagerEndOfTheCurrentSessionAdvancesAfterAnEarlierSession(t *testing.T) {
	h := newPlaylistTestWrapper(t)
	episodeOne := newStreamPlaylistEpisode(741, 1, "1")
	episodeTwo := newStreamPlaylistEpisode(741, 2, "2")
	playlist := newPlaylistFixture("queue", episodeOne, episodeTwo)
	h.manager.clientId = "web"
	h.persistPlaylist(t, playlist)
	h.manager.startPlaylist(playlist, newClientPlaylistOptions("web"))
	h.wsEventManager.waitForPlayEpisode(t, episodeOne)

	h.sendNativeLoadedSequenceFor(t, "web", "playback-1", episodeOne)
	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateStarted
	}, playlistTestDeadline, 5*time.Millisecond)

	h.manager.ReopenEpisode()
	h.sendNativeLoadedSequenceFor(t, "web", "playback-2", episodeOne)
	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateStarted
	}, playlistTestDeadline, 5*time.Millisecond)

	current := player.BaseEvent{Session: player.SessionKey{Target: player.TargetVideoCore, ClientID: "web", PlaybackID: "playback-2"}}
	h.backend.send(&player.CompletedEvent{BaseEvent: current, CurrentTime: 1200, Duration: 1200})
	h.backend.send(&player.EndedEvent{BaseEvent: current, AutoNext: false})

	h.wsEventManager.waitForPlayEpisode(t, episodeTwo)
	require.Same(t, episodeTwo, h.currentEpisode())
	require.True(t, episodeOne.IsCompleted)

	h.manager.StopPlaylist("done")
}

// waitFor reports whether cond became true before the timeout.
func waitFor(timeout time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return cond()
}

func TestPlaylistManagerNativeTerminationStopsPlaylist(t *testing.T) {
	// when the native player closes during playback, the playlist should stop and clear its state.
	h := newPlaylistTestWrapper(t)
	episodeOne := newStreamPlaylistEpisode(801, 1, "1")
	playlist := newPlaylistFixture("queue", episodeOne)
	h.manager.clientId = "web"
	h.persistPlaylist(t, playlist)
	h.manager.startPlaylist(playlist, newClientPlaylistOptions("web"))

	require.Eventually(t, func() bool {
		return h.currentEpisode() != nil && h.currentEpisode().Episode.AniDBEpisode == "1"
	}, time.Second, 10*time.Millisecond)

	h.sendNativeLoadedSequence(t, "web", episodeOne)
	require.Eventually(t, func() bool {
		return h.manager.playerType.Load() == NativePlayer && h.manager.state.Load() == StateStarted
	}, time.Second, 10*time.Millisecond)

	h.backend.send(&player.TerminatedEvent{BaseEvent: h.backend.base("web")})

	require.Eventually(t, func() bool {
		return !h.hasPlaylist() && h.currentEpisode() == nil
	}, time.Second, 10*time.Millisecond)
	require.Contains(t, h.wsEventManager.eventTypesForClient("web"), events.InfoToast)
}

func TestPlaylistManagerListenToEventsReopensCurrentEpisode(t *testing.T) {
	// reopen should send the currently selected episode back to the client without changing selection.
	h := newPlaylistTestWrapper(t)
	episodeOne := newStreamPlaylistEpisode(901, 1, "1")
	playlist := newPlaylistFixture("queue", episodeOne)
	h.manager.currentPlaylistData = mo.Some(&playlistData{playlist: playlist, options: newClientPlaylistOptions("web")})
	h.manager.currentEpisode = mo.Some(episodeOne)
	h.manager.clientId = "web"

	h.sendPlaylistClientEvent(t, "web", ClientEvent{Type: ClientEventReopenEpisode})

	playEvent := h.wsEventManager.waitForPlaylistServerEvent(t, ServerEventPlayEpisode)
	playPayload, ok := playEvent.Payload.(playEpisodePayload)
	require.True(t, ok)
	require.Same(t, episodeOne, playPayload.PlaylistEpisode)
}

type playlistTestWrapper struct {
	database       *db.Database
	wsEventManager *recordingPlaylistWSEventManager
	platform       *testmocks.FakePlatform
	backend        *testBackend
	manager        *Manager
}

// mobile/ passes no playlist store. A start event (handled in the listenToEvents goroutine, which
// has no recover), completing an episode and stopping a finished playlist must not panic: the
// start is refused with an error toast, the save and the delete are skipped with a log line.
func TestPlaylistManagerWithoutPlaylistStore(t *testing.T) {
	h := newPlaylistTestWrapperWithStore(t, false)
	require.Nil(t, h.manager.playlists)

	// Start: refused with an error toast; the listener goroutine keeps running.
	h.sendPlaylistClientEvent(t, "web", ClientEvent{Type: ClientEventStart, Payload: startPlaylistPayload{
		DbId:                    1,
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
	}, time.Second, 10*time.Millisecond)
	require.Equal(t, anime.ErrPlaylistsUnavailable.Error(), h.wsEventManager.lastDirectedEvent(t, events.ErrorToast).payload)
	require.False(t, h.hasPlaylist())
	require.False(t, h.manager.isStartingPlaylist.Load())

	// The listener survived: it still answers the current-playlist request.
	h.sendPlaylistClientEvent(t, "web", ClientEvent{Type: ClientEventCurrentPlaylist})
	h.wsEventManager.waitForPlaylistServerEvent(t, ServerEventCurrentPlaylist)

	// Completing the current episode skips the save but still updates the progress.
	episodeOne := newStreamPlaylistEpisode(701, 1, "1")
	playlist := newPlaylistFixture("queue", episodeOne)
	playlist.DbId = 1
	h.manager.stateMu.Lock()
	h.manager.clientId = "web"
	h.manager.currentPlaylistData = mo.Some(&playlistData{playlist: playlist, options: newClientPlaylistOptions("web")})
	h.manager.currentEpisode = mo.Some(episodeOne)
	h.manager.stateMu.Unlock()
	h.manager.markCurrentAsCompleted()
	require.Eventually(t, func() bool {
		return len(h.platform.UpdateEntryProgressCalls()) == 1
	}, time.Second, 10*time.Millisecond)

	// Stopping the finished playlist skips the delete (no invalidation) and resets the state.
	h.manager.StopPlaylist("done")
	require.False(t, h.hasPlaylist())
	require.Eventually(t, func() bool {
		for _, eventType := range h.wsEventManager.eventTypesForClient("web") {
			if eventType == events.InfoToast {
				return true
			}
		}
		return false
	}, time.Second, 10*time.Millisecond)
	require.Never(t, func() bool {
		for _, eventType := range h.wsEventManager.eventTypesForClient("web") {
			if eventType == events.InvalidateQueries {
				return true
			}
		}
		return false
	}, 200*time.Millisecond, 10*time.Millisecond)
}

// newPlaylistTestWrapper builds a manager on the mpv core backend (no player is ever launched).
func newPlaylistTestWrapper(t *testing.T) *playlistTestWrapper {
	t.Helper()
	return newPlaylistTestWrapperWithStore(t, true)
}

// newPlaylistTestWrapperWithStore builds the wrapper; withStore false leaves NewManagerOptions.Playlists
// nil, as on mobile/ (no core.ConfigOptions.NewPlaylists).
func newPlaylistTestWrapperWithStore(t *testing.T, withStore bool) *playlistTestWrapper {
	t.Helper()

	env := testutil.NewTestEnv(t)
	logger := util.NewLogger()
	database := env.MustNewDatabase(logger)
	wsEventManager := &recordingPlaylistWSEventManager{MockWSEventManager: events.NewMockWSEventManager(logger)}
	platformImpl := testmocks.NewFakePlatformBuilder().Build()
	platformInterface := platform.Platform(platformImpl)
	var provider metadata_provider.Provider
	continuityManager := continuity.NewManager(&continuity.NewManagerOptions{
		FileCacher: env.NewCacher("playlist-continuity"),
		Logger:     logger,
		Database:   database,
	})
	continuityManager.SetSettings(&continuity.Settings{WatchContinuityEnabled: false})
	backend := &testBackend{events: make(chan player.Event, 100)}
	mediacoreCoordinator := mediacore.NewCoordinator(mediacore.NewCoordinatorOptions{
		Logger:              logger,
		MetadataProviderRef: util.NewRef(provider),
		ContinuityManager:   continuityManager,
		PlatformRef:         util.NewRef(platformInterface),
		IsOfflineRef:        util.NewRef(false),
		Backends: map[player.Target]mediacore.Backend{
			player.TargetVideoCore: backend,
		},
	})
	t.Cleanup(func() { shutdownMediacore(t, mediacoreCoordinator) })

	var store anime.PlaylistStore
	if withStore {
		store = playlists.NewStore(database)
	}
	manager := NewManager(&NewManagerOptions{
		MediacoreCoordinator: mediacoreCoordinator,
		Logger:               logger,
		PlatformRef:          util.NewRef(platformInterface),
		WSEventManager:       wsEventManager,
		Playlists:            store,
	})
	manager.currentPlaylistData = mo.None[*playlistData]()
	manager.currentEpisode = mo.None[*anime.PlaylistEpisode]()
	manager.state.Store(StateIdle)
	manager.playerType.Store("")

	return &playlistTestWrapper{
		database:       database,
		wsEventManager: wsEventManager,
		platform:       platformImpl,
		backend:        backend,
		manager:        manager,
	}
}

// currentEpisode and hasPlaylist read the manager's state through its locked getters: the playlist
// goroutines write it while the test (or require.Eventually's goroutine) reads it.
func (h *playlistTestWrapper) currentEpisode() *anime.PlaylistEpisode {
	episode, _ := h.manager.getCurrentEpisode()
	return episode
}

func (h *playlistTestWrapper) hasPlaylist() bool {
	_, ok := h.manager.getPlaylistData()
	return ok
}

func (h *playlistTestWrapper) sendPlaylistClientEvent(t *testing.T, clientID string, payload ClientEvent) {
	t.Helper()
	h.waitForClientSubscriber(t, "playlist-manager")

	h.wsEventManager.MockSendClientEvent(&events.WebsocketClientEvent{
		ClientID: clientID,
		Type:     events.PlaylistEvent,
		Payload:  payload,
	})
}

// testBackend is a mediacore backend driven by the test: it stands for the native player (the
// tests used the desktop app's mpv core, parked in S-16c) and sends the player events the
// playlist listens to, for playback "playback-1".
type testBackend struct {
	events chan player.Event
}

func (b *testBackend) Target() player.Target                           { return player.TargetVideoCore }
func (b *testBackend) OpenAndAwait(string, string)                     {}
func (b *testBackend) AbortOpen(string, string)                        {}
func (b *testBackend) Watch(string, *player.PlaybackInfo)              {}
func (b *testBackend) Error(string, error)                             {}
func (b *testBackend) Execute(player.SessionKey, player.Command) error { return nil }
func (b *testBackend) Terminate(player.SessionKey)                     {}
func (b *testBackend) Events() <-chan player.Event                     { return b.events }
func (b *testBackend) Close() error                                    { return nil }
func (b *testBackend) PullStatus() (player.PlaybackStatus, bool) {
	return player.PlaybackStatus{}, false
}
func (b *testBackend) GetPlaylist() (*player.PlaylistState, bool) { return nil, false }
func (b *testBackend) GetSkipData() (*player.SkipData, bool)      { return nil, false }

func (b *testBackend) base(clientID string) player.BaseEvent {
	return player.BaseEvent{Session: player.SessionKey{Target: player.TargetVideoCore, ClientID: clientID, PlaybackID: "playback-1"}}
}

func (b *testBackend) send(ev player.Event) { b.events <- ev }

func (h *playlistTestWrapper) sendNativeLoadedSequence(t *testing.T, clientID string, episode *anime.PlaylistEpisode) {
	t.Helper()
	h.sendNativeLoadedSequenceFor(t, clientID, "playback-1", episode)
}

// sendNativeLoadedSequenceFor is sendNativeLoadedSequence for a player session of its own
// (playbackID): the media core takes it over from the previous one.
func (h *playlistTestWrapper) sendNativeLoadedSequenceFor(t *testing.T, clientID, playbackID string, episode *anime.PlaylistEpisode) {
	t.Helper()

	base := player.BaseEvent{Session: player.SessionKey{Target: player.TargetVideoCore, ClientID: clientID, PlaybackID: playbackID}}
	info := &player.PlaybackInfo{
		ID:           playbackID,
		PlaybackType: player.PlaybackTypeTorrent,
		Media:        episode.Episode.BaseAnime,
		Episode:      episode.Episode,
	}
	h.manager.mediacoreCoordinator.(*mediacore.Coordinator).Watch(player.TargetVideoCore, clientID, info)
	h.backend.send(&player.PlaybackLoadedEvent{BaseEvent: base, State: player.PlaybackState{ClientID: clientID, PlaybackInfo: info}})
	h.backend.send(&player.LoadedMetadataEvent{BaseEvent: base, CurrentTime: 0, Duration: 1200})
}

// waitForDispatch starts listening to the media core's events and returns a function that waits
// until it passed on an event that match accepts. The media core passes events on one at a time,
// in order, so the playlist's listener gets that event before any event sent after the wait.
func (h *playlistTestWrapper) waitForDispatch(t *testing.T, match func(player.Event) bool) (wait func()) {
	t.Helper()
	seen := make(chan struct{})
	var once sync.Once
	stop := h.manager.mediacoreCoordinator.RegisterEventCallback(func(ev player.Event) bool {
		if match(ev) {
			once.Do(func() { close(seen) })
			return false
		}
		return true
	})
	t.Cleanup(stop)
	return func() {
		t.Helper()
		select {
		case <-seen:
		case <-time.After(playlistTestDeadline):
			t.Fatal("the media core never passed the event on")
		}
	}
}

func (h *playlistTestWrapper) waitForClientSubscriber(t *testing.T, id string) {
	t.Helper()

	require.Eventually(t, func() bool {
		return h.wsEventManager.ClientEventSubscribers.Has(id)
	}, time.Second, 10*time.Millisecond)
}

func (h *playlistTestWrapper) persistPlaylist(t *testing.T, playlist *anime.Playlist) {
	t.Helper()

	data, err := json.Marshal(playlist.Episodes)
	require.NoError(t, err)
	entry := &models.Playlist{
		Name:  playlist.Name,
		Value: data,
	}
	require.NoError(t, h.database.Handle().Gorm().Create(entry).Error)
	playlist.DbId = entry.ID
}

type recordingDirectedEvent struct {
	clientID  string
	eventType string
	payload   interface{}
}

type recordingPlaylistWSEventManager struct {
	*events.MockWSEventManager
	mu        sync.Mutex
	directed  []recordingDirectedEvent
	broadcast []recordingDirectedEvent
	// beforeSend, when set (before the manager runs), is called before an event to a client is
	// recorded; a test uses it to hold the manager at that point.
	beforeSend func(eventType string, payload interface{})
}

// playlistTestDeadline bounds the waits for the playlist goroutines. They take milliseconds; the
// deadline is there so a broken run fails instead of hanging, long enough for a loaded machine
// running the race detector.
const playlistTestDeadline = 10 * time.Second

// waitForPlayEpisode waits for a "play episode" event for that episode (any one, not only the
// last) and returns it.
func (m *recordingPlaylistWSEventManager) waitForPlayEpisode(t *testing.T, episode *anime.PlaylistEpisode) ServerEvent {
	t.Helper()

	var found ServerEvent
	require.Eventually(t, func() bool {
		var ok bool
		found, ok = m.findPlayEpisode(episode)
		return ok
	}, playlistTestDeadline, 5*time.Millisecond, "no play-episode event for episode %s", episode.Episode.AniDBEpisode)
	return found
}

// findPlayEpisode returns a "play episode" event sent so far for that episode, if any.
func (m *recordingPlaylistWSEventManager) findPlayEpisode(episode *anime.PlaylistEpisode) (ServerEvent, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, directed := range m.directed {
		event, ok := directed.payload.(ServerEvent)
		if !ok || directed.eventType != string(events.PlaylistEvent) || event.Type != ServerEventPlayEpisode {
			continue
		}
		if payload, ok := event.Payload.(playEpisodePayload); ok && payload.PlaylistEpisode == episode {
			return event, true
		}
	}
	return ServerEvent{}, false
}

func (m *recordingPlaylistWSEventManager) SendEvent(t string, payload interface{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.broadcast = append(m.broadcast, recordingDirectedEvent{eventType: t, payload: payload})
}

func (m *recordingPlaylistWSEventManager) SendEventTo(clientID string, t string, payload interface{}, _ ...bool) {
	if m.beforeSend != nil {
		m.beforeSend(t, payload)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.directed = append(m.directed, recordingDirectedEvent{clientID: clientID, eventType: t, payload: payload})
}

func (m *recordingPlaylistWSEventManager) lastPlaylistServerEvent(t *testing.T, eventType PlaylistServerEventType) ServerEvent {
	t.Helper()

	event, ok := m.tryLastPlaylistServerEvent(eventType)
	if ok {
		return event
	}
	t.Fatalf("playlist server event %s not found", eventType)
	return ServerEvent{}
}

func (m *recordingPlaylistWSEventManager) waitForPlaylistServerEvent(t *testing.T, eventType PlaylistServerEventType) ServerEvent {
	t.Helper()

	var event ServerEvent
	require.Eventually(t, func() bool {
		var ok bool
		event, ok = m.tryLastPlaylistServerEvent(eventType)
		return ok
	}, time.Second, 10*time.Millisecond)
	return event
}

func (m *recordingPlaylistWSEventManager) tryLastPlaylistServerEvent(eventType PlaylistServerEventType) (ServerEvent, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.directed) - 1; i >= 0; i-- {
		if m.directed[i].eventType != string(events.PlaylistEvent) {
			continue
		}
		event, ok := m.directed[i].payload.(ServerEvent)
		if ok && event.Type == eventType {
			return event, true
		}
	}
	return ServerEvent{}, false
}

func (m *recordingPlaylistWSEventManager) lastDirectedEvent(t *testing.T, eventType string) recordingDirectedEvent {
	t.Helper()

	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.directed) - 1; i >= 0; i-- {
		if m.directed[i].eventType == eventType {
			return m.directed[i]
		}
	}
	t.Fatalf("directed event %s not found", eventType)
	return recordingDirectedEvent{}
}

func (m *recordingPlaylistWSEventManager) eventTypesForClient(clientID string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()

	ret := make([]string, 0)
	for _, event := range m.directed {
		if event.clientID == clientID {
			ret = append(ret, event.eventType)
		}
	}
	return ret
}

type currentPlaylistPayload struct {
	PlaylistEpisode *anime.PlaylistEpisode `json:"playlistEpisode"`
	Playlist        *anime.Playlist        `json:"playlist"`
}

func decodeCurrentPlaylistPayload(t *testing.T, event ServerEvent) currentPlaylistPayload {
	t.Helper()

	data, err := json.Marshal(event.Payload)
	require.NoError(t, err)
	var payload currentPlaylistPayload
	require.NoError(t, json.Unmarshal(data, &payload))
	return payload
}

func newClientPlaylistOptions(clientID string) *startPlaylistPayload {
	return &startPlaylistPayload{
		ClientId:                clientID,
		LocalFilePlaybackMethod: ClientPlaybackMethodNativePlayer,
		StreamPlaybackMethod:    ClientPlaybackMethodNativePlayer,
	}
}

func newPlaylistFixture(name string, episodes ...*anime.PlaylistEpisode) *anime.Playlist {
	playlist := anime.NewPlaylist(name)
	playlist.SetEpisodes(episodes)
	return playlist
}

func newStreamPlaylistEpisode(mediaID int, episodeNumber int, aniDBEpisode string) *anime.PlaylistEpisode {
	title := "playlist anime"
	media := testmocks.NewBaseAnimeBuilder(mediaID, title).
		WithUserPreferredTitle(title).
		WithEpisodes(12).
		Build()
	media.IDMal = nil

	return &anime.PlaylistEpisode{
		Episode: &anime.Episode{
			BaseAnime:      media,
			EpisodeNumber:  episodeNumber,
			ProgressNumber: episodeNumber,
			AniDBEpisode:   aniDBEpisode,
			DisplayTitle:   "Episode",
		},
		WatchType: anime.WatchTypeTorrent,
	}
}

// shutdownMediacore stops the media core and waits for its work, so nothing outlives the test.
func shutdownMediacore(t *testing.T, c *mediacore.Coordinator) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Shutdown(ctx); err != nil {
		t.Errorf("media core shutdown: %v", err)
	}
}
