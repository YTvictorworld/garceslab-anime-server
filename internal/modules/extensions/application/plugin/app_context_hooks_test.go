package plugin

import (
	"sync"
	"testing"

	"seanime/internal/modules/extensions/contracts/hook"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime (S-18b (e)): there is no package-level hook manager to fall back to. An app
// context the repository didn't build (tests) gets a manager of its own on first use, the same
// one on every call (also when the first calls race), so its plugins' hooks and the plugin API's
// triggers meet; the repository's SetHookManager still wins.
func TestAppContextWithoutAHookManagerGetsItsOwn(t *testing.T) {
	ctx := NewAppContext()

	const n = 16
	got := make([]hook.Manager, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { got[i] = ctx.HookManager() })
	}
	wg.Wait()
	require.NotNil(t, got[0])
	for i := 1; i < n; i++ {
		require.True(t, got[0] == got[i], "every call returns the same manager")
	}
	require.False(t, got[0] == NewAppContext().HookManager(), "another app context gets another manager")

	server := hook.NewHookManager(hook.NewHookManagerOptions{})
	ctx.SetHookManager(server)
	require.True(t, ctx.HookManager() == server, "the manager the repository sets wins")
}
