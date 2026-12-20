package core

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"
)

// backgroundWork tracks goroutines that stopping the server waits for: the ones the profiles
// runtime starts on its own, waited for before the profiles database closes (#315), and the ones
// started with App.RunInBackground (#325). Before, the mark watching started when a device's
// player opened an episode (OnDirectSessionPlaying) was a bare goroutine: it could still be
// writing the profile's list after shutdown had closed profiles.db.
//
// The zero value is ready to use. After stop, start runs nothing.
type backgroundWork struct {
	mu      sync.Mutex
	closing bool
	// ctx ends on stop: the work started here sees it as cancelled.
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	running map[string]int
}

// start runs fn in a goroutine with a context that keeps parent's values but not its deadline or
// cancellation (the request that started it can end first) and ends on stop instead. It reports
// false, without running fn, once stop was called.
func (b *backgroundWork) start(name string, parent context.Context, fn func(ctx context.Context)) bool {
	b.mu.Lock()
	if b.closing {
		b.mu.Unlock()
		return false
	}
	b.initLocked()
	b.wg.Add(1)
	b.running[name]++
	stopCtx := b.ctx
	b.mu.Unlock()

	ctx, cancel := context.WithCancel(context.WithoutCancel(parent))
	unlink := context.AfterFunc(stopCtx, cancel)
	go func() {
		defer func() {
			unlink()
			cancel()
			b.mu.Lock()
			if b.running[name]--; b.running[name] <= 0 {
				delete(b.running, name)
			}
			b.mu.Unlock()
			b.wg.Done()
		}()
		fn(ctx)
	}()
	return true
}

func (b *backgroundWork) initLocked() {
	if b.ctx == nil {
		b.ctx, b.cancel = context.WithCancel(context.Background())
		b.running = map[string]int{}
	}
}

// stop cancels the running work and refuses new work. It never waits and can be called again.
func (b *backgroundWork) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closing = true
	b.initLocked()
	b.cancel()
}

// wait waits for the running work until ctx ends; then it returns ctx's error and the names of
// the work still running ("name xN"), sorted.
func (b *backgroundWork) wait(ctx context.Context) ([]string, error) {
	done := make(chan struct{})
	go func() {
		b.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil, nil
	case <-ctx.Done():
	}
	b.mu.Lock()
	still := make([]string, 0, len(b.running))
	for name, n := range b.running {
		still = append(still, fmt.Sprintf("%s x%d", name, n))
	}
	b.mu.Unlock()
	if len(still) == 0 { // ended right as ctx did
		return nil, nil
	}
	slices.Sort(still)
	return still, ctx.Err()
}

// profilesShutdownTimeout bounds how long stopping the server waits for the profiles runtime's
// background work (a mark watching normally ends in milliseconds; a stuck AniList call must not
// hold the shutdown or an update restart), like the playback module's limit (#279).
const profilesShutdownTimeout = 10 * time.Second
