package plugin_ui

import (
	goja_bindings "seanime/internal/modules/extensions/application/gojabindings"

	"github.com/dop251/goja"
)

func (c *Context) bindChromeDP(obj *goja.Object) {
	// Garceslab Anime (#285): the UI runtime is owned by its scheduler, so the promise callbacks
	// run as scheduler jobs (NewChromeDP sent them to a channel nobody read: the promises never
	// settled), and the ones that arrive after the plugin is unloaded are dropped.
	cdp := goja_bindings.NewChromeDPWithScheduler(c.vm, c.scheduler)

	_ = obj.Set("chromeDP", cdp)

	c.registerOnCleanup(func() {
		c.logger.Debug().Msg("plugin: Terminating ChromeDP")
		cdp.Close()
	})
}
