package viewersessions

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	playback "seanime/internal/modules/playback/contracts"
	profilesapp "seanime/internal/modules/profiles/application"
	registry "seanime/internal/modules/profiles/application/sessions"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeStreams is a debrid stream start whose next start fails right away (failNow) or keeps the
// late-failure hook for the test to fire (hooks, one per start).
type fakeStreams struct {
	playback.Streams
	mu      sync.Mutex
	failNow bool
	hooks   []func()
	claims  []func() (func(), error)
}

func (f *fakeStreams) StartStream(ctx context.Context, _ *playback.StartStreamOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hooks = append(f.hooks, playback.StartFailedHook(ctx))
	f.claims = append(f.claims, playback.RelayClaim(ctx))
	if f.failNow {
		return errors.New("fake: no release")
	}
	return nil
}

func (f *fakeStreams) setFailNow(v bool) {
	f.mu.Lock()
	f.failNow = v
	f.mu.Unlock()
}

// hook returns the late-failure hook of start i.
func (f *fakeStreams) hook(t *testing.T, i int) func() {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	require.Greater(t, len(f.hooks), i)
	require.NotNil(t, f.hooks[i], "a relayed start gets a late-failure hook")
	return f.hooks[i]
}

func (f *fakeStreams) SetDirectStreamObserver(playback.DirectStreamObserver)         {}
func (f *fakeStreams) CancelStreamFor(string, *playback.CancelStreamOptions)         {}
func (f *fakeStreams) CancelDirectStream(string, *playback.CancelStreamOptions) bool { return false }
func (f *fakeStreams) CancelDirectStreamOf(string, string, *playback.CancelStreamOptions) bool {
	return false
}

// failedStartEnv is the viewer sessions with the real registry (3 slots) and the real relayed
// lane, two direct sessions of other profiles, and profiles 3 (Carl) and 4 (Dana).
type failedStartEnv struct {
	svc     *Service
	reg     *registry.Registry
	lane    *profilesapp.PlaybackLane
	streams *fakeStreams
	carl    context.Context
	dana    context.Context
}

func newFailedStartEnv(t *testing.T) *failedStartEnv {
	t.Helper()
	logger := zerolog.Nop()
	e := &failedStartEnv{
		reg:     registry.New(registry.Options{Max: 3}),
		lane:    profilesapp.NewPlaybackLaneAt(time.Now),
		streams: &fakeStreams{},
		carl:    profiles.WithProfile(context.Background(), &profiles.Profile{ID: 3, Name: "Carl"}),
		dana:    profiles.WithProfile(context.Background(), &profiles.Profile{ID: 4, Name: "Dana"}),
	}
	e.svc = New(Ports{
		Viewers: func() sessions.Registry { return e.reg },
		Lane:    func() profiles.PlaybackLane { return e.lane },
		Streams: func() playback.Streams { return e.streams },
		Logger:  &logger,
	})
	e.svc.Install()
	t.Cleanup(e.svc.Close)
	for i, client := range []string{"tv-a", "tv-b"} {
		_, err := e.reg.Acquire(sessions.AcquireRequest{ClientID: client, ProfileID: int64(i + 1), MediaID: 10 + i, Episode: 1})
		require.NoError(t, err)
	}
	return e
}

// startRelayed starts a stream through the server (the native player) for ctx's profile.
func (e *failedStartEnv) startRelayed(ctx context.Context, client string) error {
	return e.svc.Start(ctx, &playback.StartStreamOptions{ClientId: client, MediaId: 30, EpisodeNumber: 1, PlaybackType: playback.PlaybackTypeNativePlayer}, "TV")
}

// fourthDeviceStarts reports whether Dana's TV gets a direct slot (then frees it again).
func (e *failedStartEnv) fourthDeviceStarts(t *testing.T) bool {
	t.Helper()
	_, err := e.reg.Acquire(sessions.AcquireRequest{ClientID: "tv-d", ProfileID: 4, MediaID: 40, Episode: 1})
	if err != nil {
		require.ErrorIs(t, err, sessions.ErrLanesFull)
		return false
	}
	e.reg.Release("tv-d", 0, 0, sessions.ReasonStopped)
	return true
}

func (e *failedStartEnv) laneBusy() bool {
	_, busy := e.lane.ActiveOwner()
	return busy
}

// A relayed start that fails frees the lane it took, before the route answers or later.
func TestFailedRelayedStartFreesTheLane(t *testing.T) {
	t.Run("fails before answering", func(t *testing.T) {
		e := newFailedStartEnv(t)
		e.streams.setFailNow(true)
		require.Error(t, e.startRelayed(e.carl, "tv-c"))
		require.False(t, e.laneBusy())
		require.True(t, e.fourthDeviceStarts(t))
	})
	t.Run("fails later", func(t *testing.T) {
		e := newFailedStartEnv(t)
		require.NoError(t, e.startRelayed(e.carl, "tv-c"))
		require.True(t, e.laneBusy())
		require.False(t, e.fourthDeviceStarts(t), "being prepared: it holds its slot")
		e.streams.hook(t, 0)()
		require.False(t, e.laneBusy())
		require.True(t, e.fourthDeviceStarts(t))
		e.streams.hook(t, 0)() // a second call changes nothing
		require.False(t, e.laneBusy())
	})
}

// A failed retry on a device that already held the lane keeps it: only the start that took a
// free lane frees it. The earlier start's own late failure doesn't free it either (the retry
// renewed it).
func TestFailedRetryKeepsTheLaneItAlreadyHeld(t *testing.T) {
	e := newFailedStartEnv(t)
	require.NoError(t, e.startRelayed(e.carl, "tv-c"))
	e.streams.setFailNow(true)
	require.Error(t, e.startRelayed(e.carl, "tv-c"), "the retry fails")
	require.True(t, e.laneBusy(), "the device keeps its place")
	require.Equal(t, int64(3), e.lane.OwnerID())
	require.False(t, e.fourthDeviceStarts(t))
	e.streams.hook(t, 0)()
	require.True(t, e.laneBusy(), "the first start's late failure: the retry renewed the lane")
}

// A late failure that comes after a newer start took the lane (same device, or another device
// of the same profile) leaves the newer start's lane alone, also when both happen at once.
func TestLateFailureDoesNotFreeANewerStartsLane(t *testing.T) {
	t.Run("same device", func(t *testing.T) {
		e := newFailedStartEnv(t)
		require.NoError(t, e.startRelayed(e.carl, "tv-c"))
		require.NoError(t, e.startRelayed(e.carl, "tv-c"))
		e.streams.hook(t, 0)()
		require.True(t, e.laneBusy())
		require.False(t, e.fourthDeviceStarts(t))
	})
	t.Run("another device of the profile", func(t *testing.T) {
		e := newFailedStartEnv(t)
		require.NoError(t, e.startRelayed(e.carl, "tv-c"))
		require.NoError(t, e.startRelayed(e.carl, "phone-c"))
		e.streams.hook(t, 0)()
		require.True(t, e.laneBusy())
		require.Equal(t, int64(3), e.lane.OwnerID())
	})
	t.Run("at the same time", func(t *testing.T) {
		e := newFailedStartEnv(t)
		require.NoError(t, e.startRelayed(e.carl, "tv-c"))
		late := e.streams.hook(t, 0)
		var wg sync.WaitGroup
		wg.Add(3)
		go func() { defer wg.Done(); late() }()
		go func() { defer wg.Done(); assert.NoError(t, e.startRelayed(e.carl, "tv-c")) }()
		go func() { defer wg.Done(); e.svc.Cancel("tv-c", &playback.CancelStreamOptions{}) }()
		wg.Wait()
		// Whichever came first, the newer start holds the lane at the end.
		require.True(t, e.laneBusy())
		require.Equal(t, int64(3), e.lane.OwnerID())
		require.False(t, e.fourthDeviceStarts(t))
	})
	t.Run("a failure doesn't free another profile's lane", func(t *testing.T) {
		e := newFailedStartEnv(t)
		e.reg.Release("tv-b", 0, 0, sessions.ReasonStopped)
		require.NoError(t, e.startRelayed(e.carl, "tv-c"))
		late := e.streams.hook(t, 0)
		late()
		require.NoError(t, e.startRelayed(e.dana, "tv-d"), "the lane is free again: Dana takes it")
		late()
		require.True(t, e.laneBusy())
		require.Equal(t, int64(4), e.lane.OwnerID())
	})
}
