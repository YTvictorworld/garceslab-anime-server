// Package legacyapp is the bridge between the routes that moved from internal/handlers into the
// modules (refactor step S-19 (b)) and the legacy app (core.App) that still owns their parts.
//
// Each module's webapi declares, in an App interface, only what its routes read from the legacy
// app; App here implements all of them over a *core.App, so internal/host passes one value to
// every module and the modules never import internal/core. The methods read core.App on every
// call (as the handlers read its fields), so a part that core replaces (a settings save, the
// AniList login) is seen at once. The package goes away with core.App.
package legacyapp

import (
	"seanime/internal/catalog/anilistcache"
	"seanime/internal/catalog/fillermanager"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/core"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/events"
	anime "seanime/internal/library/entries"
	"seanime/internal/library_explorer"
	"seanime/internal/modules/catalog/contracts/platform"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/modules/extensions/contracts/hook"
	continuity "seanime/internal/modules/library/contracts/continuity"
	playback "seanime/internal/modules/playback/contracts"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/system/contracts/features"
	"seanime/internal/player"
	"seanime/internal/torrents/torrent"
	"seanime/internal/torrentstream"
	"seanime/internal/updater"
	"seanime/internal/user"
	"seanime/internal/util"
	"seanime/internal/util/filecache"
	"seanime/internal/util/result"

	"github.com/rs/zerolog"
)

// App is the legacy app as the modules' routes see it. The methods of core.App (the settings in
// use, the collections, the AniList account...) are promoted; the fields are read by the getters
// below. (A getter shadows the core.App field of the same name.)
type App struct {
	*core.App
}

// New returns the adapter over app.
func New(app *core.App) *App { return &App{App: app} }

// Core returns the legacy app (internal/host and tests only).
func (a *App) Core() *core.App { return a.App }

// Database is the app database (seanime.db).
func (a *App) Database() *db.Database { return a.App.Database }

// Logger is the server's logger.
func (a *App) Logger() *zerolog.Logger { return a.App.Logger }

// WSEventManager sends events to the clients' websockets.
func (a *App) WSEventManager() *events.WSEventManager { return a.App.WSEventManager }

// Version is Seanime's version the server reports.
func (a *App) Version() string { return a.App.Version }

// ServerReady reports whether the server finished starting.
func (a *App) ServerReady() bool { return a.App.ServerReady() }

// IsDesktopSidecar reports whether the server runs as the desktop app's sidecar.
func (a *App) IsDesktopSidecar() bool { return a.App.IsDesktopSidecar }

// ShowTour is the version whose changelog tour the web shows ("" for none).
func (a *App) ShowTour() string { return a.App.ShowTour }

// FeatureFlags are the experimental feature flags of the configuration.
func (a *App) FeatureFlags() features.FeatureFlags { return a.App.FeatureFlags }

// FeatureManager says which features the flags switched off.
func (a *App) FeatureManager() *features.FeatureManager { return a.App.FeatureManager }

// OnFlushLogs writes the buffered logs to the log file (nil: nothing to flush).
func (a *App) OnFlushLogs() func() { return a.App.OnFlushLogs }

// Updater checks for app updates and announcements.
func (a *App) Updater() *updater.Updater { return a.App.Updater }

// SelfUpdater installs an app update.
func (a *App) SelfUpdater() *updater.SelfUpdater { return a.App.SelfUpdater }

// ServerPasswordHash is the hash of the server password the clients send ("" without a password).
func (a *App) ServerPasswordHash() string { return a.App.ServerPasswordHash }

// The legacy app's parts the routes use (each the core.App field of the same name).

// AnilistPlatformRef is the AniList platform in use (it changes with the AniList login).
func (a *App) AnilistPlatformRef() *util.Ref[platform.Platform] { return a.App.AnilistPlatformRef }

// AnilistHealth is the health of the AniList cache layers.
func (a *App) AnilistHealth() *anilistcache.Health { return a.App.AnilistHealth }

// MetadataProviderRef is the anime metadata provider in use.
func (a *App) MetadataProviderRef() *util.Ref[metadata_provider.Provider] {
	return a.App.MetadataProviderRef
}

// FillerManager fetches and keeps the filler episodes.
func (a *App) FillerManager() *fillermanager.FillerManager { return a.App.FillerManager }

// HookManager is the server's hook manager (the plugin hooks).
func (a *App) HookManager() hook.Manager { return a.App.HookManager }

// ExtensionRepository is the extensions module's repository.
func (a *App) ExtensionRepository() extension.Repository { return a.App.ExtensionRepository }

// FileCacher keeps the file caches.
func (a *App) FileCacher() *filecache.Cacher { return a.App.FileCacher }

// OnRefreshAnilistCollectionFuncs are the callbacks an AniList collection refresh runs.
func (a *App) OnRefreshAnilistCollectionFuncs() *result.Map[string, func()] {
	return a.App.OnRefreshAnilistCollectionFuncs
}

// TorrentRepository searches the torrent providers.
func (a *App) TorrentRepository() *torrent.Repository { return a.App.TorrentRepository }

// TorrentstreamRepository is torrent streaming.
func (a *App) TorrentstreamRepository() *torrentstream.Repository {
	return a.App.TorrentstreamRepository
}

// DebridClientRepository is the playback module's debrid client (nil: none).
func (a *App) DebridClientRepository() playback.DebridClient { return a.App.DebridClientRepository }

// MediastreamRepository is the playback module's transcoder.
func (a *App) MediastreamRepository() player.Transcoder { return a.App.MediastreamRepository }

// VideoCore is the playback module's video core.
func (a *App) VideoCore() player.VideoCore { return a.App.VideoCore }

// ContinuityManager is the library module's watch history manager.
func (a *App) ContinuityManager() continuity.Manager { return a.App.ContinuityManager }

// LibraryExplorer is the library explorer (parked; its routes answer 501).
func (a *App) LibraryExplorer() *library_explorer.LibraryExplorer { return a.App.LibraryExplorer }

// Playlists saves the playlists (the library module's queries; nil: none, mobile/).
func (a *App) Playlists() anime.PlaylistStore { return a.App.Playlists }

// The configuration values the routes read ("" or nil without a configuration, as in tests).

// HasConfig reports whether the app has a configuration (tests may build one without).
func (a *App) HasConfig() bool { return a.App.Config != nil }

// ServerPassword is the server password ("" for none).
func (a *App) ServerPassword() string {
	if a.App.Config == nil {
		return ""
	}
	return a.App.Config.Server.Password
}

// ServerAccessAllowlist are the extra hosts and origins allowed to use the server.
func (a *App) ServerAccessAllowlist() []string {
	if a.App.Config == nil {
		return nil
	}
	return a.App.Config.Server.AccessAllowlist
}

// ServerOffline is the configuration's offline setting.
func (a *App) ServerOffline() bool {
	return a.App.Config != nil && a.App.Config.Server.Offline
}

// AppDataDir is the server's data folder.
func (a *App) AppDataDir() string {
	if a.App.Config == nil {
		return ""
	}
	return a.App.Config.Data.AppDataDir
}

// LogsDir is the folder of the server's log files ("" for none).
func (a *App) LogsDir() string {
	if a.App.Config == nil {
		return ""
	}
	return a.App.Config.Logs.Dir
}

// AnilistClientID is the AniList client id of the configuration.
func (a *App) AnilistClientID() string {
	if a.App.Config == nil {
		return ""
	}
	return a.App.Config.Anilist.ClientID
}

// The settings in use (core.App's SecondarySettings snapshot, one value each).

// MediastreamSettings are the transcoding settings in use (nil until loaded).
func (a *App) MediastreamSettings() *models.MediastreamSettings {
	return a.App.SecondarySettings().Mediastream
}

// TorrentstreamSettings are the torrent streaming settings in use (nil until loaded).
func (a *App) TorrentstreamSettings() *models.TorrentstreamSettings {
	return a.App.SecondarySettings().Torrentstream
}

// DebridSettings are the debrid settings in use (nil until loaded).
func (a *App) DebridSettings() *models.DebridSettings {
	return a.App.SecondarySettings().Debrid
}

// The profiles.

// Profiles is the profiles service (nil: the server has no profiles, mobile/).
func (a *App) Profiles() profiles.Service { return a.App.Profiles }

// HasProfilesRuntime reports whether the app has the profiles runtime (the per-profile lists,
// settings and history; nil in offline mode and without profiles).
func (a *App) HasProfilesRuntime() bool { return a.App.ProfilesRuntime != nil }

// ProfileUser is the user the web sees for a profile (the server's AniList account is never
// shown while the server has profiles).
func (a *App) ProfileUser(p *profiles.Profile) *user.User { return core.ProfileUser(p) }
