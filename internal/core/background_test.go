package core

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// #325: the work started with RunInBackground is waited for by ShutdownBackground, which the
// server's cleanup calls: its context ends, and the stop returns only once the work has ended.
func TestShutdownBackgroundWaitsForTheWork(t *testing.T) {
	logger := zerolog.Nop()
	app := &App{Logger: &logger}
	started, release, cancelled := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var saved atomic.Bool
	app.RunInBackground("save", func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(cancelled)
		<-release
		saved.Store(true)
	})
	waitFor(t, started, "the work to start")

	shutdown := make(chan error, 1)
	go func() { shutdown <- app.ShutdownBackground(context.Background()) }()
	waitFor(t, cancelled, "the stop to end the work's context") // the stop has begun...
	select {
	case err := <-shutdown:
		t.Fatalf("ShutdownBackground returned (%v) while the work was running", err)
	default: // ...and waits: the work can't end before release closes.
	}
	close(release)
	require.NoError(t, <-shutdown)
	require.True(t, saved.Load())
}

// The wait is bounded (a stuck write doesn't hold an update restart), and once the server is
// stopping new work runs in its caller, so its write still lands.
func TestShutdownBackgroundGivesUpAndLaterWorkRunsInTheCaller(t *testing.T) {
	logger := zerolog.Nop()
	app := &App{Logger: &logger}
	release := make(chan struct{})
	started := make(chan struct{})
	app.RunInBackground("stuck", func(context.Context) {
		close(started)
		<-release
	})
	waitFor(t, started, "the work to start")
	over, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, app.ShutdownBackground(over), context.Canceled)

	ran := false
	app.RunInBackground("late", func(ctx context.Context) {
		require.NoError(t, ctx.Err())
		ran = true
	})
	require.True(t, ran, "work started while stopping runs before RunInBackground returns")

	close(release)
	require.NoError(t, app.ShutdownBackground(context.Background()))
}

// A panic in background work is logged and the stop still returns.
func TestRunInBackgroundSurvivesAPanic(t *testing.T) {
	logger := zerolog.Nop()
	app := &App{Logger: &logger}
	app.RunInBackground("panics", func(context.Context) { panic("boom") })
	require.NoError(t, app.ShutdownBackground(context.Background()))
}
