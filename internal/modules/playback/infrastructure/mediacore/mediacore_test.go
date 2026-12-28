package mediacore

import (
	"bytes"
	"context"
	"fmt"
	"seanime/internal/database/models"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/modules/library/application/continuity"
	continuitycontract "seanime/internal/modules/library/contracts/continuity"
	"seanime/internal/player"
	"seanime/internal/testmocks"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

type mockBackend struct {
	target      player.Target
	eventsCh    chan player.Event
	watchedInfo *player.PlaybackInfo
}

var _ Backend = (*mockBackend)(nil)

func newMockBackend(target player.Target) *mockBackend {
	return &mockBackend{
		target:   target,
		eventsCh: make(chan player.Event, 10),
	}
}

func (m *mockBackend) Target() player.Target {
	return m.target
}

func (m *mockBackend) OpenAndAwait(clientID, state string) {}
func (m *mockBackend) AbortOpen(clientID, reason string)   {}
func (m *mockBackend) Watch(clientID string, info *player.PlaybackInfo) {
	m.watchedInfo = info
}
func (m *mockBackend) Error(clientID string, err error) {}
func (m *mockBackend) Execute(session player.SessionKey, cmd player.Command) error {
	return nil
}
func (m *mockBackend) Terminate(session player.SessionKey) {}
func (m *mockBackend) Events() <-chan player.Event {
	return m.eventsCh
}
func (m *mockBackend) Close() error {
	close(m.eventsCh)
	return nil
}
func (m *mockBackend) PullStatus() (player.PlaybackStatus, bool) {
	return player.PlaybackStatus{}, false
}
func (m *mockBackend) GetPlaylist() (*player.PlaylistState, bool) {
	return nil, false
}
func (m *mockBackend) GetSkipData() (*player.SkipData, bool) {
	return nil, false
}

func TestCoordinatorRoutingAndStaleRejection(t *testing.T) {
	mbMpv := newMockBackend(secondTarget)
	mbVc := newMockBackend(player.TargetVideoCore)

	backends := map[player.Target]Backend{
		secondTarget:           mbMpv,
		player.TargetVideoCore: mbVc,
	}

	coordinator := NewCoordinator(NewCoordinatorOptions{
		Logger:   new(zerolog.Nop()),
		Backends: backends,
	})
	defer shutdownCoordinator(t, coordinator)

	sub := coordinator.Subscribe("test")
	defer coordinator.Unsubscribe("test")

	sess, ok := coordinator.GetActiveSession()
	require.False(t, ok)
	require.Empty(t, sess.PlaybackID)

	// mpvcore, client-1
	coordinator.OpenAndAwait(secondTarget, "client-1", "Opening...")
	sess, ok = coordinator.GetActiveSession()
	require.False(t, ok) // session shouldnt be active
	require.Equal(t, secondTarget, sess.Target)
	require.Equal(t, "client-1", sess.ClientID)
	require.Empty(t, sess.PlaybackID)

	// 3. send stale status event from VideoCore
	mbVc.eventsCh <- &player.StatusEvent{
		BaseEvent: player.BaseEvent{
			Session: player.SessionKey{
				Target:     player.TargetVideoCore,
				ClientID:   "client-1",
				PlaybackID: "stale-1",
			},
		},
		CurrentTime: 10.0,
		Duration:    100.0,
	}

	mbMpv.eventsCh <- &player.PlaybackLoadedEvent{
		BaseEvent: player.BaseEvent{
			Session: player.SessionKey{
				Target:     secondTarget,
				ClientID:   "client-1",
				PlaybackID: "play-1",
			},
		},
		State: player.PlaybackState{
			ClientID: "client-1",
			PlaybackInfo: &player.PlaybackInfo{
				ID:           "play-1",
				Target:       secondTarget,
				PlaybackType: player.PlaybackTypeLocalFile,
			},
		},
	}

	var lastEvent player.Event
	select {
	case ev := <-sub.Events():
		lastEvent = ev
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Timeout waiting for event")
	}

	loadedEv, ok := lastEvent.(*player.PlaybackLoadedEvent)
	require.True(t, ok)
	require.Equal(t, "play-1", loadedEv.State.PlaybackInfo.ID)

	sess, ok = coordinator.GetActiveSession()
	require.True(t, ok)
	require.Equal(t, "play-1", sess.PlaybackID)

	mbMpv.eventsCh <- &player.StatusEvent{
		BaseEvent: player.BaseEvent{
			Session: player.SessionKey{
				Target:     secondTarget,
				ClientID:   "client-1",
				PlaybackID: "play-1",
			},
		},
		CurrentTime: 20.0,
		Duration:    100.0,
		Paused:      false,
	}

	select {
	case ev := <-sub.Events():
		lastEvent = ev
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Timeout waiting for status event")
	}

	statusEv, ok := lastEvent.(*player.StatusEvent)
	require.True(t, ok)
	require.Equal(t, 20.0, statusEv.CurrentTime)

	mbMpv.eventsCh <- &player.StatusEvent{
		BaseEvent: player.BaseEvent{
			Session: player.SessionKey{
				Target:     secondTarget,
				ClientID:   "client-1",
				PlaybackID: "stale-2",
			},
		},
		CurrentTime: 30.0,
		Duration:    100.0,
	}

	mbMpv.eventsCh <- &player.StatusEvent{
		BaseEvent: player.BaseEvent{
			Session: player.SessionKey{
				Target:     secondTarget,
				ClientID:   "client-1",
				PlaybackID: "play-1",
			},
		},
		CurrentTime: 40.0,
		Duration:    100.0,
	}

	select {
	case ev := <-sub.Events():
		lastEvent = ev
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Timeout waiting for final status event")
	}

	statusEv, ok = lastEvent.(*player.StatusEvent)
	require.True(t, ok)
	require.Equal(t, 40.0, statusEv.CurrentTime)
}

func TestCoordinatorStaleCommandRejection(t *testing.T) {
	mbMpv := newMockBackend(secondTarget)

	coordinator := NewCoordinator(NewCoordinatorOptions{
		Logger: new(zerolog.Nop()),
		Backends: map[player.Target]Backend{
			secondTarget: mbMpv,
		},
	})
	defer shutdownCoordinator(t, coordinator)

	coordinator.Watch(secondTarget, "client-1", &player.PlaybackInfo{ID: "play-1"})

	err := coordinator.Execute(player.SessionKey{
		Target:     secondTarget,
		ClientID:   "client-1",
		PlaybackID: "play-1",
	}, player.Command{Type: player.CommandPause})
	require.NoError(t, err)

	err = coordinator.Execute(player.SessionKey{
		Target:     secondTarget,
		ClientID:   "client-1",
		PlaybackID: "stale-session",
	}, player.Command{Type: player.CommandPause})
	require.Error(t, err)
	require.Contains(t, err.Error(), "session mismatch or stale command")
}

func TestCoordinatorRestoresContinuityBeforeWatch(t *testing.T) {
	env := testutil.NewTestEnv(t)
	logger := env.Logger()
	continuityManager := continuity.NewManager(&continuity.NewManagerOptions{
		FileCacher: env.NewCacher("continuity-restore"),
		Logger:     logger,
	})
	continuityManager.SetSettings(&continuity.Settings{WatchContinuityEnabled: true})
	require.NoError(t, continuityManager.UpdateWatchHistoryItem(&continuity.UpdateWatchHistoryItemOptions{
		MediaId:       42,
		EpisodeNumber: 3,
		CurrentTime:   45,
		Duration:      100,
		Kind:          continuity.MediastreamKind,
	}))

	backend := newMockBackend(secondTarget)
	coordinator := NewCoordinator(NewCoordinatorOptions{
		Logger:            logger,
		ContinuityManager: continuityManager,
		Backends: map[player.Target]Backend{
			secondTarget: backend,
		},
	})
	defer shutdownCoordinator(t, coordinator)

	coordinator.Watch(secondTarget, "client-1", &player.PlaybackInfo{
		ID:      "play-1",
		Media:   &anilist.BaseAnime{ID: 42},
		Episode: &anime.Episode{EpisodeNumber: 3},
	})

	require.NotNil(t, backend.watchedInfo)
	require.NotNil(t, backend.watchedInfo.InitialState)
	require.NotNil(t, backend.watchedInfo.InitialState.CurrentTime)
	require.Equal(t, 45.0, *backend.watchedInfo.InitialState.CurrentTime)
}

func TestCoordinatorPersistsContinuityOnPause(t *testing.T) {
	env := testutil.NewTestEnv(t)
	logger := env.Logger()
	continuityManager := continuity.NewManager(&continuity.NewManagerOptions{
		FileCacher: env.NewCacher("continuity-persist"),
		Logger:     logger,
	})
	continuityManager.SetSettings(&continuity.Settings{WatchContinuityEnabled: true})

	backend := newMockBackend(secondTarget)
	coordinator := NewCoordinator(NewCoordinatorOptions{
		Logger:            logger,
		ContinuityManager: continuityManager,
		Backends: map[player.Target]Backend{
			secondTarget: backend,
		},
	})
	defer shutdownCoordinator(t, coordinator)
	coordinator.SetupSharedEffects()
	coordinator.OpenAndAwait(secondTarget, "client-1", "Opening...")

	session := player.SessionKey{Target: secondTarget, ClientID: "client-1", PlaybackID: "play-1"}
	backend.eventsCh <- &player.PlaybackLoadedEvent{
		BaseEvent: player.BaseEvent{Session: session},
		State: player.PlaybackState{
			ClientID: "client-1",
			PlaybackInfo: &player.PlaybackInfo{
				ID:           "play-1",
				PlaybackType: player.PlaybackTypeLocalFile,
				Media:        &anilist.BaseAnime{ID: 84},
				Episode:      &anime.Episode{EpisodeNumber: 6},
			},
		},
	}
	backend.eventsCh <- &player.PausedEvent{
		BaseEvent:   player.BaseEvent{Session: session},
		CurrentTime: 61,
		Duration:    100,
	}

	require.Eventually(t, func() bool {
		history := continuityManager.GetWatchHistoryItem(84)
		return history != nil && history.Found && history.Item != nil && history.Item.CurrentTime == 61
	}, time.Second, 10*time.Millisecond)
}

func newProgressTestCoordinator(t *testing.T) (*Coordinator, *mockBackend, *testmocks.FakePlatform) {
	t.Helper()

	backend := newMockBackend(player.TargetVideoCore)

	fakePlatform := testmocks.NewFakePlatformBuilder().
		WithAnimeCollection(&anilist.AnimeCollection{
			MediaListCollection: &anilist.AnimeCollection_MediaListCollection{
				Lists: []*anilist.AnimeCollection_MediaListCollection_Lists{},
			},
		}).
		Build()

	var platformImpl platform.Platform = fakePlatform

	coordinator := NewCoordinator(NewCoordinatorOptions{
		Logger:       testutil.NewTestEnv(t).Logger(),
		PlatformRef:  util.NewRef(platformImpl),
		IsOfflineRef: util.NewRef(false),
		Backends: map[player.Target]Backend{
			player.TargetVideoCore: backend,
		},
	})
	t.Cleanup(func() { shutdownCoordinator(t, coordinator) })

	coordinator.SetSettings(&models.Settings{
		Library: &models.LibrarySettings{AutoUpdateProgress: true},
	})
	coordinator.SetupSharedEffects()

	return coordinator, backend, fakePlatform
}

func webPlayerSession(playbackID string) player.SessionKey {
	return player.SessionKey{
		Target:     player.TargetVideoCore,
		ClientID:   "client-1",
		PlaybackID: playbackID,
	}
}

func webPlayerLoadedEvent(playbackID string, episodeNumber int) *player.PlaybackLoadedEvent {
	return &player.PlaybackLoadedEvent{
		BaseEvent: player.BaseEvent{Session: webPlayerSession(playbackID)},
		State: player.PlaybackState{
			ClientID: "client-1",
			PlaybackInfo: &player.PlaybackInfo{
				ID:           playbackID,
				Target:       player.TargetVideoCore,
				Renderer:     player.RendererWeb,
				PlaybackType: player.PlaybackTypeLocalFile,
				Media:        testmocks.NewBaseAnimeBuilder(1234, "Sample Anime").Build(),
				Episode: &anime.Episode{
					EpisodeNumber:  episodeNumber,
					ProgressNumber: episodeNumber,
				},
			},
		},
	}
}

func webPlayerCompletedEvent(playbackID string) *player.CompletedEvent {
	return &player.CompletedEvent{
		BaseEvent:   player.BaseEvent{Session: webPlayerSession(playbackID)},
		CurrentTime: 1400,
		Duration:    1440,
	}
}

func requireProgressCalls(t *testing.T, fakePlatform *testmocks.FakePlatform, expected ...int) {
	t.Helper()

	require.Eventually(t, func() bool {
		return len(fakePlatform.UpdateEntryProgressCalls()) == len(expected)
	}, time.Second, 10*time.Millisecond, "expected %d progress update(s), got %+v", len(expected), fakePlatform.UpdateEntryProgressCalls())

	calls := fakePlatform.UpdateEntryProgressCalls()
	for i, progress := range expected {
		require.Equal(t, 1234, calls[i].MediaID)
		require.Equal(t, progress, calls[i].Progress)
	}
}

func TestCoordinatorUpdatesProgressOnCompletion(t *testing.T) {
	_, backend, fakePlatform := newProgressTestCoordinator(t)

	backend.eventsCh <- webPlayerLoadedEvent("/library/episode-13.mkv", 13)
	backend.eventsCh <- webPlayerCompletedEvent("/library/episode-13.mkv")

	requireProgressCalls(t, fakePlatform, 13)
}

// Starting the next episode without terminating the previous playback must not have the new session
// rejected as stale.
func TestCoordinatorUpdatesProgressForNextEpisodeWithoutTerminate(t *testing.T) {
	_, backend, fakePlatform := newProgressTestCoordinator(t)

	backend.eventsCh <- webPlayerLoadedEvent("/library/episode-13.mkv", 13)
	backend.eventsCh <- webPlayerCompletedEvent("/library/episode-13.mkv")
	requireProgressCalls(t, fakePlatform, 13)

	backend.eventsCh <- webPlayerLoadedEvent("/library/episode-14.mkv", 14)
	backend.eventsCh <- webPlayerCompletedEvent("/library/episode-14.mkv")

	requireProgressCalls(t, fakePlatform, 13, 14)
}

func TestCoordinatorUpdatesProgressForNextEpisodeAfterTerminate(t *testing.T) {
	_, backend, fakePlatform := newProgressTestCoordinator(t)

	backend.eventsCh <- webPlayerLoadedEvent("/library/episode-13.mkv", 13)
	backend.eventsCh <- webPlayerCompletedEvent("/library/episode-13.mkv")
	requireProgressCalls(t, fakePlatform, 13)

	backend.eventsCh <- &player.TerminatedEvent{
		BaseEvent: player.BaseEvent{Session: webPlayerSession("/library/episode-13.mkv")},
	}
	backend.eventsCh <- webPlayerLoadedEvent("/library/episode-14.mkv", 14)
	backend.eventsCh <- webPlayerCompletedEvent("/library/episode-14.mkv")

	requireProgressCalls(t, fakePlatform, 13, 14)
}

// The session can be torn down right after the video completes (auto next episode).
func TestCoordinatorUpdatesProgressWhenTerminatedRightAfterCompletion(t *testing.T) {
	_, backend, fakePlatform := newProgressTestCoordinator(t)

	backend.eventsCh <- webPlayerLoadedEvent("/library/episode-13.mkv", 13)
	backend.eventsCh <- webPlayerCompletedEvent("/library/episode-13.mkv")
	backend.eventsCh <- &player.TerminatedEvent{
		BaseEvent: player.BaseEvent{Session: webPlayerSession("/library/episode-13.mkv")},
	}

	requireProgressCalls(t, fakePlatform, 13)
}

// A completion the user had unmarked during the playback (web player eye) doesn't mark the
// episode watched again, but it is still a completion for everything else.
func TestCoordinatorKeepsProgressWhenCompletionAsksTo(t *testing.T) {
	_, backend, fakePlatform := newProgressTestCoordinator(t)

	backend.eventsCh <- webPlayerLoadedEvent("/library/episode-13.mkv", 13)
	completed := webPlayerCompletedEvent("/library/episode-13.mkv")
	completed.KeepProgress = true
	backend.eventsCh <- completed

	require.Never(t, func() bool {
		return len(fakePlatform.UpdateEntryProgressCalls()) > 0
	}, 300*time.Millisecond, 10*time.Millisecond)

	// The next completion without the flag updates it as usual.
	backend.eventsCh <- webPlayerLoadedEvent("/library/episode-14.mkv", 14)
	backend.eventsCh <- webPlayerCompletedEvent("/library/episode-14.mkv")
	requireProgressCalls(t, fakePlatform, 14)
}

func TestCoordinatorDoesNotUpdateProgressWhenDisabled(t *testing.T) {
	coordinator, backend, fakePlatform := newProgressTestCoordinator(t)

	coordinator.SetSettings(&models.Settings{
		Library: &models.LibrarySettings{AutoUpdateProgress: false},
	})

	backend.eventsCh <- webPlayerLoadedEvent("/library/episode-13.mkv", 13)
	backend.eventsCh <- webPlayerCompletedEvent("/library/episode-13.mkv")

	require.Never(t, func() bool {
		return len(fakePlatform.UpdateEntryProgressCalls()) > 0
	}, 300*time.Millisecond, 10*time.Millisecond)
}

// secondTarget is a second player for the tests that switch between backends (the desktop mpv
// core, the other real target, is parked).
const secondTarget player.Target = "second"

// blockingContinuity is a continuity manager whose watch history write blocks until unblock is
// closed, like a slow trim of the history after the save (#279).
type blockingContinuity struct {
	continuitycontract.Manager // only the methods below are called
	unblock                    <-chan player.Event
	started                    chan struct{}
	startOnce                  sync.Once
	finished                   atomic.Bool
}

func (b *blockingContinuity) GetSettings() *continuitycontract.Settings {
	return &continuitycontract.Settings{WatchContinuityEnabled: true}
}

func (b *blockingContinuity) UpdateWatchHistoryItem(*continuitycontract.UpdateWatchHistoryItemOptions) error {
	b.startOnce.Do(func() { close(b.started) })
	for range b.unblock {
	}
	b.finished.Store(true)
	return nil
}

func waitClosed(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func pauseEvents(target player.Target) []player.Event {
	session := player.SessionKey{Target: target, ClientID: "client-1", PlaybackID: "play-1"}
	return []player.Event{
		&player.PlaybackLoadedEvent{
			BaseEvent: player.BaseEvent{Session: session},
			State: player.PlaybackState{
				ClientID: "client-1",
				PlaybackInfo: &player.PlaybackInfo{
					ID:           "play-1",
					PlaybackType: player.PlaybackTypeLocalFile,
					Media:        &anilist.BaseAnime{ID: 84},
					Episode:      &anime.Episode{EpisodeNumber: 6},
				},
			},
		},
		&player.PausedEvent{BaseEvent: player.BaseEvent{Session: session}, CurrentTime: 61, Duration: 100},
	}
}

// Shutdown must not return while the watch history write the coordinator started on its event
// goroutine is still running (#279): the write here only ends once Close has begun (it waits
// for a subscriber channel that Close closes), so Shutdown has to wait for it.
func TestCoordinatorCloseWaitsForWatchHistoryWrite(t *testing.T) {
	backend := newMockBackend(secondTarget)
	writes := &blockingContinuity{started: make(chan struct{})}
	coordinator := NewCoordinator(NewCoordinatorOptions{
		Logger:            new(zerolog.Nop()),
		ContinuityManager: writes,
		Backends:          map[player.Target]Backend{secondTarget: backend},
	})
	writes.unblock = coordinator.Subscribe("close-watcher").Events()
	// Before the fix Close never closes the watcher: release the write when the test ends.
	t.Cleanup(func() { coordinator.Unsubscribe("close-watcher") })

	coordinator.SetupSharedEffects()
	coordinator.OpenAndAwait(secondTarget, "client-1", "Opening...")
	for _, ev := range pauseEvents(secondTarget) {
		backend.eventsCh <- ev
	}
	waitClosed(t, writes.started, "the watch history write")

	require.NoError(t, coordinator.Shutdown(context.Background()))
	require.True(t, writes.finished.Load(), "Shutdown returned while the watch history write was still running")
}

// cancellablePlatform blocks the progress update until its context is cancelled.
type cancellablePlatform struct {
	*testmocks.FakePlatform
	started   chan struct{}
	release   chan struct{}
	cancelled atomic.Bool
}

func (p *cancellablePlatform) UpdateEntryProgress(ctx context.Context, _ int, _ int, _ *int) error {
	close(p.started)
	select {
	case <-ctx.Done():
		p.cancelled.Store(true)
	case <-p.release:
	}
	return ctx.Err()
}

// Shutdown cancels the progress update started after a completed episode, and waits for it.
func TestCoordinatorCloseCancelsProgressUpdate(t *testing.T) {
	backend := newMockBackend(player.TargetVideoCore)
	fake := &cancellablePlatform{
		FakePlatform: testmocks.NewFakePlatformBuilder().
			WithAnimeCollection(&anilist.AnimeCollection{
				MediaListCollection: &anilist.AnimeCollection_MediaListCollection{},
			}).
			Build(),
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	// Before the fix the update is never cancelled: release it when the test ends.
	t.Cleanup(func() { close(fake.release) })
	var platformImpl platform.Platform = fake

	coordinator := NewCoordinator(NewCoordinatorOptions{
		Logger:      new(zerolog.Nop()),
		PlatformRef: util.NewRef(platformImpl),
		Backends:    map[player.Target]Backend{player.TargetVideoCore: backend},
	})
	coordinator.SetSettings(&models.Settings{Library: &models.LibrarySettings{AutoUpdateProgress: true}})

	backend.eventsCh <- webPlayerLoadedEvent("/library/episode-13.mkv", 13)
	backend.eventsCh <- webPlayerCompletedEvent("/library/episode-13.mkv")
	waitClosed(t, fake.started, "the progress update")

	require.NoError(t, coordinator.Shutdown(context.Background()))
	require.True(t, fake.cancelled.Load(), "Shutdown returned without cancelling the progress update")
}

// An event callback may close the coordinator: Close returns at once, even while another
// callback is stuck and while a second callback closes at the same time; a later Close returns
// too, and Shutdown waits for the stuck callback once it is released.
func TestCoordinatorCloseFromEventCallbacks(t *testing.T) {
	backend := newMockBackend(secondTarget)
	coordinator := NewCoordinator(NewCoordinatorOptions{
		Logger:   new(zerolog.Nop()),
		Backends: map[player.Target]Backend{secondTarget: backend},
	})

	// The three callbacks get the paused event before anyone closes the coordinator.
	allPaused := make(chan struct{})
	var paused sync.WaitGroup
	paused.Add(3)
	go func() { paused.Wait(); close(allPaused) }()

	// One callback is stuck until the test releases it.
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseStuck := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseStuck)
	coordinator.RegisterEventCallback(func(ev player.Event) bool {
		if _, ok := ev.(*player.PausedEvent); !ok {
			return true
		}
		paused.Done()
		<-release
		return false
	})

	// Two callbacks close the coordinator at the same time.
	closedFromCallback := make([]chan struct{}, 2)
	for i := range closedFromCallback {
		done := make(chan struct{})
		closedFromCallback[i] = done
		coordinator.RegisterEventCallback(func(ev player.Event) bool {
			if _, ok := ev.(*player.PausedEvent); !ok {
				return true
			}
			paused.Done()
			<-allPaused
			_ = coordinator.Close()
			close(done)
			return false
		})
	}

	coordinator.OpenAndAwait(secondTarget, "client-1", "Opening...")
	for _, ev := range pauseEvents(secondTarget) {
		backend.eventsCh <- ev
	}
	for i, done := range closedFromCallback {
		waitClosed(t, done, fmt.Sprintf("Close called from callback %d to return", i))
	}

	closedAgain := make(chan struct{})
	go func() { _ = coordinator.Close(); close(closedAgain) }()
	waitClosed(t, closedAgain, "a second Close to return")

	// After Close, a new subscriber gets a closed channel.
	select {
	case _, open := <-coordinator.Subscribe("late").Events():
		require.False(t, open)
	default:
		t.Fatal("a subscriber created after Close is never closed")
	}

	releaseStuck()
	shutdownCoordinator(t, coordinator)
}

// syncBuffer is a log destination safe for concurrent writes.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// A stuck event callback must not hang the coordinator's stop (#279): Close returns at once and
// Shutdown gives up when its deadline passes, logging what is still running.
func TestCoordinatorShutdownGivesUpOnStuckCallback(t *testing.T) {
	logs := &syncBuffer{}
	logger := zerolog.New(logs)
	backend := newMockBackend(secondTarget)
	coordinator := NewCoordinator(NewCoordinatorOptions{
		Logger:   &logger,
		Backends: map[player.Target]Backend{secondTarget: backend},
	})

	stuck := make(chan struct{})
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	coordinator.RegisterEventCallback(func(ev player.Event) bool {
		if _, ok := ev.(*player.PausedEvent); !ok {
			return true
		}
		close(stuck)
		<-release
		return false
	})
	coordinator.OpenAndAwait(secondTarget, "client-1", "Opening...")
	for _, ev := range pauseEvents(secondTarget) {
		backend.eventsCh <- ev
	}
	waitClosed(t, stuck, "the callback to get stuck")

	closed := make(chan struct{})
	go func() { _ = coordinator.Close(); close(closed) }()
	waitClosed(t, closed, "Close to return while a callback is stuck")

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := coordinator.Shutdown(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Contains(t, logs.String(), "event callback x1")
}

// shutdownCoordinator stops the coordinator and waits for its work, so nothing writes into the
// test's temp dir after the test.
func shutdownCoordinator(t *testing.T, c *Coordinator) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, c.Shutdown(ctx))
}
