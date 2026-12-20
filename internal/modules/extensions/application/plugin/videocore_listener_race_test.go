package plugin

import (
	"testing"
	"time"

	gojautil "seanime/internal/modules/extensions/application/gojautil"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/player"
	"seanime/internal/testutil/leakcheck"
	"seanime/internal/util/result"

	"github.com/dop251/goja"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func newRaceTestVideoCore(t *testing.T, appCtx *AppContextImpl) (*VideoCore, *goja.Runtime, *gojautil.Scheduler) {
	t.Helper()
	vm := goja.New()
	vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	scheduler := gojautil.NewScheduler()
	t.Cleanup(scheduler.Stop)
	logger := zerolog.Nop()
	p := &VideoCore{
		ctx:       appCtx,
		vm:        vm,
		logger:    &logger,
		ext:       &extension.Extension{ID: "test-ext", Name: "Test"},
		scheduler: scheduler,
		listeners: result.NewMap[string, *VideoCoreEventListener](),
	}
	obj := vm.NewObject()
	_ = obj.Set("addEventListener", p.addEventListener)
	_ = obj.Set("removeEventListener", p.removeEventListener)
	require.NoError(t, scheduler.Schedule(func() error { return vm.Set("videoCore", obj) }))
	return p, vm, scheduler
}

// Garceslab Anime (#285): removeEventListener closes the listener's channel only when the player
// event goroutine is not sending to it. It closed it at any time: a data race with the send (under
// -race), and a send after the close panics in that goroutine, which crashed the server.
func TestVideoCoreRemoveEventListenerDuringEventsIsSafe(t *testing.T) {
	appCtx, coordinator, mb := newVideoCoreTestContext(t)
	p, vm, scheduler := newRaceTestVideoCore(t, appCtx)

	coordinator.OpenAndAwait(player.TargetVideoCore, "client-1", "loading")
	coordinator.Watch(player.TargetVideoCore, "client-1", &player.PlaybackInfo{
		ID:           "playback-1",
		Target:       player.TargetVideoCore,
		Renderer:     player.RendererWeb,
		PlaybackType: player.PlaybackTypeOnlinestream,
	})
	session := player.BaseEvent{Session: player.SessionKey{Target: player.TargetVideoCore, ClientID: "client-1", PlaybackID: "playback-1"}}

	// The player keeps sending events while the plugin adds and removes its listener.
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case mb.eventsCh <- &player.PausedEvent{BaseEvent: session, CurrentTime: 1, Duration: 2}:
				time.Sleep(20 * time.Microsecond) // don't fill the coordinator's event bus
			}
		}
	}()
	t.Cleanup(func() { close(stop); <-done })

	for range 100 {
		require.NoError(t, scheduler.Schedule(func() error {
			_, err := vm.RunString(`videoCore.addEventListener("video-paused", () => {})`)
			return err
		}))
		time.Sleep(time.Millisecond)
		// Removed from another goroutine than the one that delivers the events: nothing orders
		// the two, as with a plugin's scheduler.
		p.removeEventListener(goja.FunctionCall{Arguments: []goja.Value{vm.ToValue("video-paused")}})
	}
}

// Calling addEventListener twice for the same event replaces the listener; the old one's goroutine
// must end. It stayed forever (also after the plugin was unloaded, which only walks the listeners
// that are still registered).
func TestVideoCoreAddEventListenerTwiceLeavesNoGoroutineBehind(t *testing.T) {
	appCtx, _, _ := newVideoCoreTestContext(t)
	_, vm, scheduler := newRaceTestVideoCore(t, appCtx)
	base := leakcheck.Baseline(t)

	require.NoError(t, scheduler.Schedule(func() error {
		_, err := vm.RunString(`
			for (let i = 0; i < 10; i++) {
				videoCore.addEventListener("video-paused", () => {})
			}
			videoCore.removeEventListener("video-paused")
		`)
		return err
	}))

	leakcheck.Goroutines(t, base)
}
