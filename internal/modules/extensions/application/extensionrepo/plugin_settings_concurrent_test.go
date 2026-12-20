package extension_repo

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Granting a plugin's permissions while a tray is pinned must keep both changes (#276). Each
// change read the settings, changed them and saved them without a lock: when both read before
// either saved, the last save dropped the other change. The hook holds the first reader until the
// second one has read too (or for a while, once the second waits for the lock instead).
func TestConcurrentGrantAndPinKeepBothChanges(t *testing.T) {
	repo, _ := newExternalExtensionTestRepository(t)
	_ = repo.GetPluginSettings() // save the defaults before the hook is set

	var (
		mu         sync.Mutex
		reads      int
		secondRead = make(chan struct{})
	)
	repo.pluginSettingsLoadedHook = func() {
		mu.Lock()
		reads++
		n := reads
		mu.Unlock()
		switch n {
		case 1:
			select {
			case <-secondRead:
			case <-time.After(300 * time.Millisecond):
			}
		case 2:
			close(secondRead)
		}
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		repo.setPluginGrantedPermissions("granted-plugin", "hash")
	}()
	go func() {
		defer wg.Done()
		repo.SetPluginSettingsPinnedTrays([]string{"pinned-plugin"})
	}()
	wg.Wait()
	repo.pluginSettingsLoadedHook = nil

	settings := repo.GetPluginSettings()
	require.Equal(t, map[string]string{"granted-plugin": "hash"}, settings.PluginGrantedPermissions, "the granted permission was lost")
	require.Equal(t, []string{"pinned-plugin"}, settings.PinnedTrayPluginIds, "the pinned tray was lost")
}
