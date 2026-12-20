package plugin

import (
	"testing"

	extension "seanime/internal/modules/extensions/contracts"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#285): once a load's storage is stopped (the plugin is unloaded), a runtime of
// that load bound later (a hook that got past the pool's closed check creates one) must not
// register a new state: nothing would ever stop it, and the registry would keep it and the
// extension forever.
func TestStorageBoundAfterStopRegistersNoState(t *testing.T) {
	appCtx, logger := newStorageTestAppContext(t)
	ext := &extension.Extension{ID: t.Name()}

	first, _, _ := bindTestStorageFor(t, appCtx, logger, ext)
	first.Stop() // the unload

	late, _, _ := bindTestStorageFor(t, appCtx, logger, ext)

	appCtx.storages.mu.Lock()
	_, registered := appCtx.storages.states[ext]
	appCtx.storages.mu.Unlock()
	require.False(t, registered, "a state was registered for an unloaded load")

	// The late binding still reads and writes the database; its watches are not registered.
	require.NoError(t, late.Set("key", "value"))
	value, err := late.Get("key")
	require.NoError(t, err)
	require.Equal(t, "value", value)
}
