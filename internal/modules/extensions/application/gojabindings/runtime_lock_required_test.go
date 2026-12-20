package goja_bindings

import (
	"testing"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (S-18b (e)): fetch and ChromeDP get the runtime's lock from the caller (the
// runtime manager's RuntimeLock) instead of looking it up in a package-level registry. Binding
// them without it would let their callbacks run on the runtime unserialised, so it fails at once.
func TestBindingsNeedTheRuntimeLock(t *testing.T) {
	require.PanicsWithValue(t, "goja_bindings: fetch bound without the runtime's lock", func() {
		BindFetch("no-lock", goja.New(), nil)
	})
	require.PanicsWithValue(t, "goja_bindings: ChromeDP bound without a scheduler or the runtime's lock", func() {
		BindChromeDP(goja.New(), nil)
	})
	require.PanicsWithValue(t, "goja_bindings: ChromeDP bound without a scheduler or the runtime's lock", func() {
		BindChromeDPWithScheduler(goja.New(), nil)
	})
}
