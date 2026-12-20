package extension_repo

import (
	"fmt"
	"path/filepath"
	"slices"

	plugin_ui "seanime/internal/modules/extensions/application/plugin/ui"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/util"
	"seanime/internal/util/filecache"

	"github.com/samber/lo"
)

const (
	PluginSettingsKey    = "1"
	PluginSettingsBucket = "plugin-settings"
)

var (
	ErrPluginPermissionsNotGranted = fmt.Errorf("plugin: permissions not granted")
)

type (
	StoredPluginSettingsData struct {
		PinnedTrayPluginIds      []string          `json:"pinnedTrayPluginIds"`
		PluginGrantedPermissions map[string]string `json:"pluginGrantedPermissions"` // Extension ID -> Permission Hash
	}

	PluginEpisodeTabExtensionItem struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Icon    string `json:"icon,omitempty"`
		TabName string `json:"tabName"`
		TabIcon string `json:"tabIcon,omitempty"`
	}

	pluginEpisodeTabProvider interface {
		ListAnimeEntryEpisodeTabs() []*plugin_ui.EpisodeTabItem
	}
)

// defaultStoredPluginSettingsData returns new default plugin settings.
// Garceslab Anime: it was a package variable whose address GetPluginSettings returned, so callers
// changed the shared default.
func defaultStoredPluginSettingsData() StoredPluginSettingsData {
	return StoredPluginSettingsData{
		PinnedTrayPluginIds:      []string{},
		PluginGrantedPermissions: map[string]string{},
	}
}

// GetPluginSettings returns the stored plugin settings.
// If no settings are found, it will return the default settings.
func (r *Repository) GetPluginSettings() *StoredPluginSettingsData {
	r.pluginSettingsMu.Lock()
	defer r.pluginSettingsMu.Unlock()
	return r.loadPluginSettingsLocked()
}

// loadPluginSettingsLocked reads the stored settings (saving the defaults when there are none).
// The caller holds pluginSettingsMu.
func (r *Repository) loadPluginSettingsLocked() *StoredPluginSettingsData {
	bucket := filecache.NewPermanentBucket(PluginSettingsBucket)

	var settings StoredPluginSettingsData
	found, _ := r.fileCacher.GetPerm(bucket, PluginSettingsKey, &settings)
	if !found {
		settings = defaultStoredPluginSettingsData()
		r.fileCacher.SetPerm(bucket, PluginSettingsKey, settings)
	}
	if r.pluginSettingsLoadedHook != nil {
		r.pluginSettingsLoadedHook()
	}

	return &settings
}

// updatePluginSettings reads, changes and saves the plugin settings under one lock.
// Garceslab Anime: each change read the settings, changed them and saved them without a lock, so
// two changes at the same time (granting a permission while pinning a tray) lost one (#276).
func (r *Repository) updatePluginSettings(update func(settings *StoredPluginSettingsData)) {
	r.pluginSettingsMu.Lock()
	defer r.pluginSettingsMu.Unlock()

	settings := r.loadPluginSettingsLocked()
	update(settings)
	r.fileCacher.SetPerm(filecache.NewPermanentBucket(PluginSettingsBucket), PluginSettingsKey, settings)
}

func (r *Repository) ListAnimeEntryEpisodeTabExtensions() (ret []*PluginEpisodeTabExtensionItem) {
	r.gojaExtensions.Range(func(_ string, gojaExt GojaExtension) bool {
		ext := gojaExt.GetExtension()
		if ext == nil || ext.Type != extension.TypePlugin {
			return true
		}

		provider, ok := gojaExt.(pluginEpisodeTabProvider)
		if !ok {
			return true
		}

		for _, tab := range provider.ListAnimeEntryEpisodeTabs() {
			if tab == nil {
				continue
			}
			ret = append(ret, &PluginEpisodeTabExtensionItem{
				ID:      ext.ID,
				Name:    ext.Name,
				Icon:    ext.Icon,
				TabName: tab.Name,
				TabIcon: tab.Icon,
			})
		}

		return true
	})

	return ret
}

// SetPluginSettingsPinnedTrays sets the pinned tray plugin IDs.
func (r *Repository) SetPluginSettingsPinnedTrays(pinnedTrayPluginIds []string) {
	r.updatePluginSettings(func(settings *StoredPluginSettingsData) {
		settings.PinnedTrayPluginIds = pinnedTrayPluginIds
	})
}

func (r *Repository) GrantPluginPermissions(pluginId string) {
	// Parse the ext
	ext, err := extractExtensionFromFile(filepath.Join(r.extensionDir, pluginId+".json"))
	if err != nil {
		r.logger.Error().Err(err).Str("filepath", filepath.Join(r.extensionDir, pluginId+".json")).Msg("extensions: Failed to read extension file")
		return
	}

	// Check if the extension is a plugin
	if ext.Type != extension.TypePlugin {
		r.logger.Error().Str("id", pluginId).Msg("extensions: Extension is not a plugin")
		return
	}

	// Grant the plugin permissions
	permissionHash := ext.Plugin.Permissions.GetHash()

	r.setPluginGrantedPermissions(pluginId, permissionHash)

	r.logger.Debug().Str("id", pluginId).Msg("extensions: Granted plugin permissions")

	// Reload the extension
	r.reloadExtension(pluginId)
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// setPluginGrantedPermissions sets the granted permissions for a plugin.
func (r *Repository) setPluginGrantedPermissions(pluginId string, permissionHash string) {
	r.updatePluginSettings(func(settings *StoredPluginSettingsData) {
		if settings.PluginGrantedPermissions == nil {
			settings.PluginGrantedPermissions = make(map[string]string)
		}
		settings.PluginGrantedPermissions[pluginId] = permissionHash
	})
}

// removePluginFromStoredSettings removes a plugin from the stored settings.
func (r *Repository) removePluginFromStoredSettings(pluginId string) {
	r.updatePluginSettings(func(settings *StoredPluginSettingsData) {
		delete(settings.PluginGrantedPermissions, pluginId)

		if slices.Contains(settings.PinnedTrayPluginIds, pluginId) {
			settings.PinnedTrayPluginIds = lo.Filter(settings.PinnedTrayPluginIds, func(id string, _ int) bool {
				return id != pluginId
			})
		}
	})
}

func (r *Repository) checkPluginPermissions(ext *extension.Extension) (err error) {
	defer util.HandlePanicInModuleWithError("extension_repo/checkPluginPermissions", &err)

	if ext.Type != extension.TypePlugin {
		return nil
	}

	if ext.Plugin == nil {
		return nil
	}

	// Get current plugin permission hash
	pluginPermissionHash := ext.Plugin.Permissions.GetHash()

	// If the plugin has no permissions, skip the check
	if pluginPermissionHash == "" {
		return nil
	}

	// Get stored plugin permission hash
	permissionMap := r.GetPluginSettings().PluginGrantedPermissions

	// Check if the plugin has been granted the required permissions
	granted, found := permissionMap[ext.ID]
	if !found {
		return ErrPluginPermissionsNotGranted
	}

	if granted != pluginPermissionHash {
		return ErrPluginPermissionsNotGranted
	}

	return nil
}
