package core

import (
	"context"
	"seanime/internal/util"
	"time"
)

// backgroundShutdownTimeout bounds how long stopping the server waits for the work started with
// RunInBackground (a database write ends in milliseconds; a stuck one must not hold the shutdown
// or an update restart), like profilesShutdownTimeout.
const backgroundShutdownTimeout = 10 * time.Second

// RunInBackground runs fn in a goroutine that stopping the server waits for (#325): work that
// outlives the request that starts it, such as a database write, so it isn't cut off by the
// shutdown. Before, the handlers started such work in bare goroutines nobody waited for. fn's
// context ends when the server stops; a panic in fn is logged. Once the server is stopping, fn
// runs in the caller instead, so its write still lands.
func (a *App) RunInBackground(name string, fn func(ctx context.Context)) {
	run := func(ctx context.Context) {
		defer util.HandlePanicInModuleThen("core/background", func() {})
		fn(ctx)
	}
	if !a.background.start(name, context.Background(), run) {
		run(context.Background())
	}
}

// ShutdownBackground stops the work started with RunInBackground (its context ends; work started
// from now on runs in its caller) and waits for it until ctx ends. If ctx ends first, it logs
// what is still running and returns ctx's error. It can be called again.
func (a *App) ShutdownBackground(ctx context.Context) error {
	a.background.stop()
	still, err := a.background.wait(ctx)
	if err != nil && a.Logger != nil {
		a.Logger.Warn().Strs("stillRunning", still).Msg("app: gave up waiting for the background work to stop")
	}
	return err
}
