package extension_repo

import (
	"context"
	"sync/atomic"
	"testing"

	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/testutil/leakcheck"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#285): a hook that got past its pool's closed check right before the unload
// finds the pool empty and creates a runtime, which binds $storage. That must not register a
// storage state for the unloaded load: nothing would stop it, and the global registry would keep
// it and the plugin's extension in memory forever.
func TestPluginLateHookRuntimeAfterUnloadLeavesNoStorageBehind(t *testing.T) {
	env := newPluginLeakEnv(t)
	opts := DefaultTestPluginOptions()
	opts.ID = "late-storage-plugin"
	opts.Payload = `function init() {}`
	opts.Permissions = extension.PluginPermissions{
		Scopes: []extension.PluginPermissionScope{extension.PluginPermissionStorage},
	}
	ext := newTestPluginExtension(opts)

	var freed atomic.Int32
	func() {
		p, _, err := NewGojaPlugin(ext, ext.Language, env.logger, env.manager, env.ws, env.appContext, func(string) {})
		require.NoError(t, err)
		pool := p.pool
		p.ClearInterrupt()

		// What the late hook does: the pool is drained, so it creates a runtime.
		vm, err := pool.Get(context.Background())
		require.NoError(t, err)
		pool.Put(vm)
	}()
	leakcheck.Track(ext, &freed)
	ext = nil

	leakcheck.Collected(t, &freed, 1)
}
