package playlist

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"seanime/internal/events"
	anime "seanime/internal/library/entries"
	"seanime/internal/player"

	"github.com/stretchr/testify/require"
)

// #310: when a new playlist starts, the goroutines of the one it replaces keep running for a
// moment. Nothing they do then may touch the new playlist: not their cleanup, not a stop decided
// from a player event, not the start of the old playlist playing its first episode, and not a
// player event of the old playlist still being handled or still queued.

// pausePoints holds a playlist's goroutines at the steps a test asks for (Manager.pauseAt). Set it
// up before the playlists start.
type pausePoints struct {
	mu     sync.Mutex
	points map[pausePointKey]*pausePoint
}

type pausePointKey struct {
	step     pauseStep
	playlist *anime.Playlist
}

// pausePoint is one step of one playlist: reached is closed the first time a goroutine gets there;
// with hold, that goroutine waits there until release is called.
type pausePoint struct {
	reached     chan struct{}
	reachedOnce sync.Once
	hold        bool
	release     chan struct{}
	releaseOnce sync.Once
}

func newPausePoints(t *testing.T, m *Manager) *pausePoints {
	p := &pausePoints{points: map[pausePointKey]*pausePoint{}}
	m.pauseAt = func(step pauseStep, playlist *anime.Playlist) {
		p.mu.Lock()
		point, ok := p.points[pausePointKey{step, playlist}]
		p.mu.Unlock()
		if !ok {
			return
		}
		first := false
		point.reachedOnce.Do(func() { first = true; close(point.reached) })
		if first && point.hold {
			<-point.release
		}
	}
	t.Cleanup(func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, point := range p.points {
			point.releaseNow()
		}
	})
	return p
}

func (p *pausePoints) add(step pauseStep, playlist *anime.Playlist, hold bool) *pausePoint {
	point := &pausePoint{reached: make(chan struct{}), hold: hold, release: make(chan struct{})}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.points[pausePointKey{step, playlist}] = point
	return point
}

func (p *pausePoint) releaseNow() { p.releaseOnce.Do(func() { close(p.release) }) }

func (p *pausePoint) wait(t *testing.T, what string) {
	t.Helper()
	select {
	case <-p.reached:
	case <-time.After(playlistTestDeadline):
		t.Fatalf("never reached: %s", what)
	}
}

// newTwoPlaylists persists the playlist being replaced (a) and the new one (b), two episodes each.
func newTwoPlaylists(t *testing.T, h *playlistTestWrapper, mediaID int) (a, b *anime.Playlist) {
	t.Helper()
	a = newPlaylistFixture("old", newStreamPlaylistEpisode(mediaID, 1, "1"), newStreamPlaylistEpisode(mediaID, 2, "2"))
	b = newPlaylistFixture("new", newStreamPlaylistEpisode(mediaID+1, 1, "1"), newStreamPlaylistEpisode(mediaID+1, 2, "2"))
	h.persistPlaylist(t, a)
	h.persistPlaylist(t, b)
	return a, b
}

// requireNewPlaylistIntact checks that b is still the playlist, on its first episode, and that its
// player events still reach it (its subscription to the media core is alive).
func requireNewPlaylistIntact(t *testing.T, h *playlistTestWrapper, b *anime.Playlist) {
	t.Helper()
	data, ok := h.manager.getPlaylistData()
	require.True(t, ok, "the new playlist was cleared")
	require.Same(t, b, data.playlist)
	require.Same(t, b.Episodes[0], h.currentEpisode(), "the new playlist is not on its first episode")
	_, skipped := h.wsEventManager.findPlayEpisode(b.Episodes[1])
	require.False(t, skipped, "the new playlist skipped its first episode")

	h.sendNativeLoadedSequenceFor(t, "web", "new-1", b.Episodes[0])
	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateStarted
	}, playlistTestDeadline, 5*time.Millisecond, "the new playlist no longer hears its player")
}

// The cleanup of the replaced playlist runs after the new one started (it waits for the manager
// lock the start holds). Since #339 it leaves the new playlist's state and subscription alone;
// this holds the cleanup until the new playlist is playing, then lets it run.
func TestPlaylistManagerCleanupOfTheReplacedPlaylistLeavesTheNewOneAlone(t *testing.T) {
	h := newPlaylistTestWrapper(t)
	h.manager.clientId = "web"
	a, b := newTwoPlaylists(t, h, 751)
	points := newPausePoints(t, h.manager)
	cleanup := points.add(pauseBeforeCleanup, a, true)
	oldDone := points.add(pauseListenerDone, a, false)

	h.manager.startPlaylist(a, newClientPlaylistOptions("web"))
	h.wsEventManager.waitForPlayEpisode(t, a.Episodes[0])

	h.manager.startPlaylist(b, newClientPlaylistOptions("web"))
	cleanup.wait(t, "the old playlist's cleanup")
	h.wsEventManager.waitForPlayEpisode(t, b.Episodes[0])

	cleanup.releaseNow()
	oldDone.wait(t, "the end of the old playlist's goroutine")

	requireNewPlaylistIntact(t, h, b)
	h.manager.StopPlaylist("done")
}

// The old playlist's player closes ("terminated"), and the old playlist decides to stop; the new
// playlist starts before that stop. The stop used to be "stop the current playlist", so it
// stopped the new one.
func TestPlaylistManagerStopOfTheReplacedPlaylistLeavesTheNewOneAlone(t *testing.T) {
	h := newPlaylistTestWrapper(t)
	h.manager.clientId = "web"
	a, b := newTwoPlaylists(t, h, 761)
	points := newPausePoints(t, h.manager)
	stop := points.add(pauseBeforePlayerStop, a, true)
	oldDone := points.add(pauseListenerDone, a, false)

	h.manager.startPlaylist(a, newClientPlaylistOptions("web"))
	h.wsEventManager.waitForPlayEpisode(t, a.Episodes[0])
	h.sendNativeLoadedSequenceFor(t, "web", "old-1", a.Episodes[0])
	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateStarted
	}, playlistTestDeadline, 5*time.Millisecond)

	h.backend.send(&player.TerminatedEvent{BaseEvent: player.BaseEvent{Session: player.SessionKey{Target: player.TargetVideoCore, ClientID: "web", PlaybackID: "old-1"}}})
	stop.wait(t, "the old playlist's stop")

	h.manager.startPlaylist(b, newClientPlaylistOptions("web"))
	h.wsEventManager.waitForPlayEpisode(t, b.Episodes[0])

	stop.releaseNow()
	oldDone.wait(t, "the end of the old playlist's goroutine")

	requireNewPlaylistIntact(t, h, b)
	for _, eventType := range h.wsEventManager.eventTypesForClient("web") {
		require.NotEqual(t, events.InfoToast, eventType, "the user was told the playlist stopped")
	}
	h.manager.StopPlaylist("done")
}

// The old playlist's start had not played its first episode yet when the new playlist started.
// It used to play "the next episode" of whatever playlist was current then: the new playlist's
// second episode, so the new playlist skipped its first one.
func TestPlaylistManagerStartOfTheReplacedPlaylistDoesNotPlayIntoTheNewOne(t *testing.T) {
	h := newPlaylistTestWrapper(t)
	h.manager.clientId = "web"
	a, b := newTwoPlaylists(t, h, 771)
	points := newPausePoints(t, h.manager)
	oldStart := points.add(pauseBeforeFirstEpisode, a, true)
	oldStartDone := points.add(pauseStartDone, a, false)

	h.manager.startPlaylist(a, newClientPlaylistOptions("web"))
	oldStart.wait(t, "the old playlist's start")

	h.manager.startPlaylist(b, newClientPlaylistOptions("web"))
	h.wsEventManager.waitForPlayEpisode(t, b.Episodes[0])

	oldStart.releaseNow()
	oldStartDone.wait(t, "the end of the old playlist's start")

	_, oldPlayed := h.wsEventManager.findPlayEpisode(a.Episodes[0])
	require.False(t, oldPlayed, "the replaced playlist played its first episode")
	requireNewPlaylistIntact(t, h, b)
	h.manager.StopPlaylist("done")
}

// A player event of the old playlist is still being handled when the new playlist starts, and
// another one is queued behind it. Neither may change the playlist state the new playlist uses:
// the old goroutine wrote "completed" when it finished handling the first one (and handled the
// queued "loaded metadata" too, half of the time), while the new playlist's player had not even
// loaded.
func TestPlaylistManagerReplacedPlaylistIgnoresItsPlayerEventsInFlight(t *testing.T) {
	h := newPlaylistTestWrapper(t)
	h.manager.clientId = "web"
	a, b := newTwoPlaylists(t, h, 781)
	points := newPausePoints(t, h.manager)
	oldDone := points.add(pauseListenerDone, a, false)

	// Hold the old playlist's goroutine while it handles "completed" (it tells the client the
	// episode is watched).
	var armed atomic.Bool
	held := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseHeld := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseHeld)
	h.wsEventManager.beforeSend = func(eventType string, payload interface{}) {
		if event, ok := payload.(ServerEvent); ok && eventType == string(events.PlaylistEvent) && event.Type == ServerEventCurrentPlaylist && armed.CompareAndSwap(true, false) {
			close(held)
			<-release
		}
	}

	h.manager.startPlaylist(a, newClientPlaylistOptions("web"))
	h.wsEventManager.waitForPlayEpisode(t, a.Episodes[0])
	h.sendNativeLoadedSequenceFor(t, "web", "old-1", a.Episodes[0])
	require.Eventually(t, func() bool {
		return h.manager.state.Load() == StateStarted
	}, playlistTestDeadline, 5*time.Millisecond)

	old := player.BaseEvent{Session: player.SessionKey{Target: player.TargetVideoCore, ClientID: "web", PlaybackID: "old-1"}}
	armed.Store(true)
	h.backend.send(&player.CompletedEvent{BaseEvent: old, CurrentTime: 1200, Duration: 1200})
	select {
	case <-held:
	case <-time.After(playlistTestDeadline):
		t.Fatal("the old playlist never handled its episode's completion")
	}
	queued := h.waitForDispatch(t, func(ev player.Event) bool {
		loaded, ok := ev.(*player.LoadedMetadataEvent)
		return ok && loaded.Session == old.Session
	})
	h.backend.send(&player.LoadedMetadataEvent{BaseEvent: old, CurrentTime: 0, Duration: 1200})
	queued()

	h.manager.startPlaylist(b, newClientPlaylistOptions("web"))
	h.wsEventManager.waitForPlayEpisode(t, b.Episodes[0])
	require.Equal(t, StateIdle, h.manager.state.Load())

	releaseHeld()
	oldDone.wait(t, "the end of the old playlist's goroutine")

	require.Equal(t, StateIdle, h.manager.state.Load(), "the replaced playlist changed the new playlist's state")
	requireNewPlaylistIntact(t, h, b)
	h.manager.StopPlaylist("done")
}
