package core

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/settings"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// blockingProfileSettings is a profile settings store whose Get (the first thing the mark watching
// does with the profiles database) blocks until release closes. It reports when Get starts and,
// if waitCancel, when its context is cancelled; Get otherwise ignores its context.
type blockingProfileSettings struct {
	ProfileSettingsStore
	waitCancel bool
	calls      atomic.Int32
	entered    chan struct{}
	cancelled  chan struct{}
	release    chan struct{}
}

func newBlockingProfileSettings(waitCancel bool) *blockingProfileSettings {
	return &blockingProfileSettings{
		waitCancel: waitCancel,
		entered:    make(chan struct{}),
		cancelled:  make(chan struct{}),
		release:    make(chan struct{}),
	}
}

func (s *blockingProfileSettings) Get(ctx context.Context, _ int64) (*settings.ProfileSettings, error) {
	if s.calls.Add(1) == 1 {
		close(s.entered)
	}
	if s.waitCancel {
		<-ctx.Done()
		close(s.cancelled)
	}
	<-s.release
	return nil, errors.New("profiles database closed")
}

func newBackgroundTestApp(st ProfileSettingsStore) *App {
	logger := zerolog.Nop()
	rt := &ProfilesRuntime{Settings: st, logger: &logger, watchRecent: map[string]time.Time{}}
	return &App{Logger: &logger, ProfilesRuntime: rt}
}

// waitFor fails the test if ch doesn't close within a generous limit (it only guards against a
// hang: the tests never rely on timing to pass).
func waitFor(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func profileCtx() context.Context {
	return profiles.WithProfile(context.Background(), &profiles.Profile{ID: 1, Name: "Ana"})
}

// #315: the mark watching a device's player starts (manual tracking start) ran in a bare
// goroutine, so it could still write to profiles.db after shutdown had closed it. Shutdown now
// cancels it and returns only once it has ended.
func TestProfilesRuntimeShutdownWaitsForTheMarkWatching(t *testing.T) {
	st := newBlockingProfileSettings(true)
	app := newBackgroundTestApp(st)

	// The request that started it has ended: the mark watching keeps going.
	reqCtx, endRequest := context.WithCancel(profileCtx())
	app.OnDirectSessionPlaying(reqCtx, 1, 1)
	endRequest()
	waitFor(t, st.entered, "the mark watching to start")

	shutdown := make(chan error, 1)
	go func() { shutdown <- app.ProfilesRuntime.Shutdown(context.Background()) }()

	waitFor(t, st.cancelled, "Shutdown to cancel the mark watching") // Shutdown cancelled the work...
	select {
	case err := <-shutdown:
		t.Fatalf("Shutdown returned (%v) while the mark watching was still running", err)
	default: // ...and waits: Get can't return before release closes.
	}
	close(st.release)
	select {
	case err := <-shutdown:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("Shutdown didn't return once the mark watching ended")
	}
}

// The wait is bounded: a mark watching stuck on a call that ignores its context doesn't hold the
// shutdown (or an update restart) forever; Shutdown says so and can be called again.
func TestProfilesRuntimeShutdownGivesUpOnStuckWork(t *testing.T) {
	st := newBlockingProfileSettings(false)
	app := newBackgroundTestApp(st)
	app.OnDirectSessionPlaying(profileCtx(), 1, 1)
	waitFor(t, st.entered, "the mark watching to start")

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already over: Shutdown must not wait at all
	require.ErrorIs(t, app.ProfilesRuntime.Shutdown(ctx), context.Canceled)
	still, err := app.ProfilesRuntime.background.wait(ctx)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, []string{"mark watching x1"}, still)

	close(st.release)
	require.NoError(t, app.ProfilesRuntime.Shutdown(context.Background()))
}

// Once the runtime is closed (the server is stopping), a player that opens an episode no longer
// starts a mark watching that would write to a closing profiles.db.
func TestProfilesRuntimeClosedStartsNoMarkWatching(t *testing.T) {
	st := newBlockingProfileSettings(false)
	close(st.release)
	app := newBackgroundTestApp(st)

	app.ProfilesRuntime.Close()
	app.OnDirectSessionPlaying(profileCtx(), 1, 1)
	require.NoError(t, app.ProfilesRuntime.Shutdown(context.Background()))
	require.Zero(t, st.calls.Load(), "no mark watching ran after Close")

	// Without a profiles runtime there is nothing to start.
	(&App{}).OnDirectSessionPlaying(profileCtx(), 1, 1)
}
