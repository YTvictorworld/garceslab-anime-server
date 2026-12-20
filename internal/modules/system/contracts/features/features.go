// Package features is the list of the server's features that can be switched off (the
// --disable-features and --disable-all-features flags), the manager that answers whether one is
// off, and the experimental feature flags of the configuration. Refactor step S-19 (b) moved it
// here from internal/core, so the routes in the modules (the status, the features check) can use
// it without the legacy app; the types keep their TypeScript names (INTERNAL_FeatureKey,
// INTERNAL_FeatureFlags).
package features

import (
	"github.com/rs/zerolog"
)

type (
	FeatureKey     string
	FeatureManager struct {
		disabledFeatures map[FeatureKey]bool
		DisabledFeatures []FeatureKey
		logger           *zerolog.Logger
	}
)

const (
	// ManageOfflineMode allows switching to offline mode.
	ManageOfflineMode FeatureKey = "ManageOfflineMode"
	// ViewSettings allows viewing the settings page.
	ViewSettings FeatureKey = "ViewSettings"
	// ViewLogs allows viewing the logs.
	ViewLogs FeatureKey = "ViewLogs"
	// UpdateSettings allows updating the settings.
	UpdateSettings FeatureKey = "UpdateSettings"
	ManagePlaylist FeatureKey = "ManagePlaylist"
	// ManageLocalAnimeLibrary encompasses all updates to the local anime library.
	//	- Refreshing library, update local files, opening directory etc.
	ManageLocalAnimeLibrary FeatureKey = "ManageLocalAnimeLibrary"
	// ManageAccount allows logging in and out of the user account.
	ManageAccount FeatureKey = "ManageAccount"
	// ViewAccount allows viewing the user account info.
	ViewAccount FeatureKey = "ViewAccount"
	// ManageLists allows managing AniList/Custom source/Local lists.
	//	- Adding/updating/removing entries
	ManageLists FeatureKey = "ManageLists"
	// RefreshMetadata allows refreshing anime/manga metadata from Anilist and custom sources.
	RefreshMetadata      FeatureKey = "RefreshMetadata"
	ManageMangaDownloads FeatureKey = "ManageMangaDownloads"
	WatchingLocalAnime   FeatureKey = "WatchingLocalAnime"
	TorrentStreaming     FeatureKey = "TorrentStreaming"
	DebridStreaming      FeatureKey = "DebridStreaming"
	OnlineStreaming      FeatureKey = "OnlineStreaming"
	Transcode            FeatureKey = "Transcode"
	Reading              FeatureKey = "Reading"
	// ViewAutoDownloader allows viewing the auto downloader page.
	ViewAutoDownloader FeatureKey = "ViewAutoDownloader"
	// ManageAutoDownloader allows performing actions in the auto downloader.
	ManageAutoDownloader FeatureKey = "ManageAutoDownloader"
	// ViewScanSummaries allows viewing the scan summaries.
	ViewScanSummaries FeatureKey = "ViewScanSummaries"
	ViewExtensions    FeatureKey = "ViewExtensions"
	ManageExtensions  FeatureKey = "ManageExtensions"
	ManageHomeScreen  FeatureKey = "ManageHomeScreen"
	OpenInExplorer    FeatureKey = "OpenInExplorer"
	PluginTray        FeatureKey = "PluginTray"
	ManageNakama      FeatureKey = "ManageNakama"
	ManageDebrid      FeatureKey = "ManageDebrid"
	Proxy             FeatureKey = "Proxy"
	ManageMangaSource FeatureKey = "ManageMangaSource"
	PushRequests      FeatureKey = "PushRequests"
)

// NewFeatureManager returns the manager of the features switched off by the flags: disabled (the
// --disable-features list) or, with lockDown (--disable-all-features), every feature that can be
// switched off.
func NewFeatureManager(logger *zerolog.Logger, disabled []FeatureKey, lockDown bool) *FeatureManager {
	ret := &FeatureManager{
		disabledFeatures: make(map[FeatureKey]bool),
		DisabledFeatures: disabled,
		logger:           logger,
	}

	if lockDown {
		ret.DisabledFeatures = []FeatureKey{
			ManageOfflineMode,
			ViewSettings,
			ViewLogs,
			UpdateSettings,
			ManagePlaylist,
			ManageLocalAnimeLibrary,
			ManageAccount,
			ViewAccount,
			ManageLists,
			RefreshMetadata,
			ManageMangaDownloads,
			WatchingLocalAnime,
			TorrentStreaming,
			DebridStreaming,
			OnlineStreaming,
			Reading,
			ViewAutoDownloader,
			ManageAutoDownloader,
			ViewScanSummaries,
			ViewExtensions,
			ManageExtensions,
			ManageHomeScreen,
			OpenInExplorer,
			PluginTray,
			ManageNakama,
			ManageDebrid,
			Proxy,
			Transcode,
			ManageMangaSource,
			PushRequests,
		}
	}

	for _, key := range ret.DisabledFeatures {
		ret.disabledFeatures[key] = true
	}

	if len(ret.DisabledFeatures) > 0 {
		logger.Warn().Msgf("app: Disabled features: %s", ret.DisabledFeatures)
	}

	return ret
}

func (m *FeatureManager) IsEnabled(key FeatureKey) bool {
	_, ok := m.disabledFeatures[key]
	return !ok
}

func (m *FeatureManager) IsDisabled(key FeatureKey) bool {
	_, ok := m.disabledFeatures[key]
	return ok
}

func (m *FeatureManager) HasDisabledFeatures() bool {
	return len(m.DisabledFeatures) > 0
}

func (m *FeatureManager) GetDisabledFeatureMap() map[FeatureKey]bool {
	return m.disabledFeatures
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

type (
	FeatureFlags struct {
		BuiltinTorrentClient bool `json:"builtinTorrentClient"`
		DummyDebrid          bool `json:"dummyDebrid"`
	}

	ExperimentalFeatureFlags struct {
	}
)
