package extension_repo

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Without saved plugin settings, GetPluginSettings returned a pointer to the package's default
// value, and granting permissions or pinning a tray then wrote into that shared default (and
// different requests wrote into the same map at once). A repository with no saved settings must
// always start from empty settings. Regression test (S-18b).
func TestDefaultPluginSettingsAreNotShared(t *testing.T) {
	first, _ := newExternalExtensionTestRepository(t)
	first.setPluginGrantedPermissions("granted-plugin", "hash")
	first.SetPluginSettingsPinnedTrays([]string{"pinned-plugin"})
	require.Equal(t, map[string]string{"granted-plugin": "hash"}, first.GetPluginSettings().PluginGrantedPermissions)
	require.Equal(t, []string{"pinned-plugin"}, first.GetPluginSettings().PinnedTrayPluginIds)

	second, _ := newExternalExtensionTestRepository(t)
	settings := second.GetPluginSettings()
	require.Empty(t, settings.PluginGrantedPermissions)
	require.NotNil(t, settings.PluginGrantedPermissions)
	require.Empty(t, settings.PinnedTrayPluginIds)
	require.NotNil(t, settings.PinnedTrayPluginIds)

}
