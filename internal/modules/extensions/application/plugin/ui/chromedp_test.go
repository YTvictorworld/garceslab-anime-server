package plugin_ui

import (
	"testing"
	"time"

	"seanime/internal/events"
	gojautil "seanime/internal/modules/extensions/application/gojautil"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/util"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#285): ctx.chromeDP's promises settle. Nothing read the response channel of the
// ChromeDP the UI bound, so a call never resolved nor rejected. The scrape is given a timeout that
// has already passed, so it fails at once without starting a browser, and its promise must reject.
func TestUIChromeDPPromisesSettle(t *testing.T) {
	logger := util.NewLogger()
	scheduler := gojautil.NewScheduler()
	vm := goja.New()
	vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	ui := NewUI(NewUIOptions{
		Logger:    logger,
		VM:        vm,
		WSManager: events.NewMockWSEventManager(logger),
		Scheduler: scheduler,
		Extension: &extension.Extension{ID: "chromedp-test", Plugin: &extension.PluginManifest{}},
	})
	t.Cleanup(ui.context.Stop)

	settled := make(chan string, 1)
	require.NoError(t, scheduler.Schedule(func() error {
		obj := vm.NewObject()
		ui.context.bindChromeDP(obj)
		if err := vm.Set("ctx", obj); err != nil {
			return err
		}
		if err := vm.Set("settled", func(how string) { settled <- how }); err != nil {
			return err
		}
		_, err := vm.RunString(`
			ctx.chromeDP.scrape("about:blank", { timeout: -1 }).then(
				() => settled("resolved"),
				() => settled("rejected"),
			)
		`)
		return err
	}))

	select {
	case how := <-settled:
		require.Equal(t, "rejected", how)
	case <-time.After(10 * time.Second):
		t.Fatal("the ctx.chromeDP promise never settled")
	}
}
