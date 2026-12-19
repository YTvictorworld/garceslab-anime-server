package plugin

import (
	"testing"

	"seanime/internal/testutil/leakcheck"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#271): a plugin that listens to player events and is unloaded without removing
// its listeners kept its player subscription and one goroutine per listener, forever (the player
// kept sending it events).
func TestVideoCoreListenersStopWhenThePluginUnloads(t *testing.T) {
	appCtx, _, _ := newVideoCoreTestContext(t)
	vm, obj, scheduler := bindTestVideoCore(t, appCtx)
	base := leakcheck.Baseline(t)

	require.NoError(t, scheduler.Schedule(func() error {
		if err := vm.Set("videoCore", obj.Get("videoCore")); err != nil {
			return err
		}
		_, err := vm.RunString(`
			videoCore.addEventListener("video-paused", () => {})
			videoCore.addEventListener("video-status", () => {})
		`)
		return err
	}))

	scheduler.Stop() // what unloading the plugin does

	leakcheck.Goroutines(t, base)
}
