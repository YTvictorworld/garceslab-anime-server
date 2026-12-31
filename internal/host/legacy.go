package host

import (
	"context"
	"fmt"
	"os"
	"seanime/internal/core"
	"seanime/internal/database/db"
	"seanime/internal/database/db_bridge"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/modules/catalog"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/debrid"
	debridcontracts "seanime/internal/modules/debrid/contracts"
	"seanime/internal/modules/extensions"
	"seanime/internal/modules/extensions/contracts/hook"
	"seanime/internal/modules/library"
	continuity "seanime/internal/modules/library/contracts/continuity"
	lists "seanime/internal/modules/library/contracts/lists"
	"seanime/internal/modules/playback"
	"seanime/internal/modules/profiles"
	profilesettings "seanime/internal/modules/profiles/contracts/settings"
	"seanime/internal/modules/releases"
	releasescontracts "seanime/internal/modules/releases/contracts"
	"seanime/internal/modules/security"
	"seanime/internal/modules/subtranslate"
	"seanime/internal/modules/system/contracts/features"
	"seanime/internal/releases/localfile"
	"seanime/internal/shared/eventbus"
	"seanime/internal/shared/settings"
	"seanime/internal/shared/sqlitex"
	"seanime/internal/shared/thermal"
	"seanime/internal/util/filecache"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// newSettingsStores creates the stores that cache the app settings (refactor step S-07) and the
// debrid settings (S-13) and the transcoding settings (S-15 (d)) for the whole server: core.NewApp passes them to the app database. The legacy bridge
// db.CurrSettings reads it until it is removed (S-19). (The offline mode's store went with offline
// mode, parked in S-16a.)
func newSettingsStores() core.SettingsStores {
	stores := core.SettingsStores{
		App: settings.NewStore[models.Settings](),
		// The debrid settings and the dummy debrid settings (refactor step S-13).
		Debrid:      settings.NewStore[models.DebridSettings](),
		DummyDebrid: settings.NewStore[models.DummyDebridSettings](),
		// The transcoding settings (refactor step S-15 (d), #205's follow-up).
		Mediastream: settings.NewStore[models.MediastreamSettings](),
	}
	db.UseSettingsStoreForCurrSettings(stores.App)
	return stores
}

// legacyDeps builds the modules' dependencies from core.App, the bridge while the legacy code
// owns the logger, the configuration and the databases. It shrinks as core.App empties out and
// goes away with it (refactor step S-19).
func legacyDeps(app *core.App, bus *eventbus.Bus, guards *security.Guards) Deps {
	// The server's one temperature reader, shared by subtitle translation and video conversion
	// (#100: the sensors are read once for both).
	thermometer := subtranslate.ThermometerFromEnv(os.Getenv)
	// A playback session's links carry its own token, which the password check accepts (#100).
	if m := playbackModuleOf(app); m != nil && guards != nil {
		guards.SetPlaybackLinkCheck(m.PlaybackLinkAllowed)
	}
	return Deps{
		Logger:    *app.Logger,
		Bus:       bus,
		DataDir:   app.Config.Data.AppDataDir,
		IsOffline: app.IsOffline,
		// Read on every call: the active platform changes with the AniList login.
		ActivePlatform: app.AnilistPlatformRef.Get,
		CatalogCache:   catalogCacheOf(app),
		TVPlayback:     app.TVUpdatesPlayback(),
		Profiles:       profilesModuleOf(app),
		ProfilesPorts:  profilesPorts(app, guards),
		ProfileLists:   func() lists.Lists { return profileListsOf(app) },
		// The collection is refreshed by legacy code (core.App) until it moves (S-15/S-19).
		RefreshCollection:    func(ctx context.Context) { _, _ = app.RefreshAnimeCollectionCtx(ctx) },
		ProfilesRuntimeReady: func() bool { return app.ProfilesRuntime != nil },
		Playback:             playbackModuleOf(app),
		PlaybackPorts:        playbackPorts(app, guards, thermometer),
		Extensions:           extensionsModuleOf(app),
		ExtensionsPorts:      extensionsPorts(app, guards),
		Subtranslate:         subtranslateDeps(app, thermometer), // Garceslab Anime (subtranslate.go)
	}
}

// profilesDBSchemas are the versioned migrations of profiles.db, one per module with tables in
// it (refactor step S-20): the profiles module's first (the others' tables reference
// profiles(id)), then the library's and the catalog's. database is seanime.db (nil: none), from
// which the profiles' version 3 copies the server's viewer settings into every profile (#101).
func profilesDBSchemas(database *db.Database) []sqlitex.ModuleSchema {
	return profilesDBSchemasWith(viewerDefaultsOf(database))
}

// profilesDBSchemasWith is profilesDBSchemas with the viewer settings' source given (nil: none).
func profilesDBSchemasWith(viewerDefaults func() *profilesettings.ProfileSettings) []sqlitex.ModuleSchema {
	others := profiles.ProfilesDBOtherTables{Library: library.ProfilesDBLegacyTables(), Catalog: catalog.ProfilesDBLegacyTables()}
	return []sqlitex.ModuleSchema{profiles.ProfilesDBSchema(others, viewerDefaults), library.ProfilesDBSchema(), catalog.ProfilesDBSchema()}
}

// viewerDefaultsOf reads the server's values of the per-profile settings from seanime.db (#101):
// the global, debrid and torrent streaming settings (nil without a database).
func viewerDefaultsOf(database *db.Database) func() *profilesettings.ProfileSettings {
	if database == nil {
		return nil
	}
	return func() *profilesettings.ProfileSettings {
		global, err := database.GetSettings()
		if err != nil || global == nil || global.ID == 0 {
			global = nil
		}
		debrid, found := database.GetDebridSettings()
		if !found {
			debrid = nil
		}
		ts, found := database.GetTorrentstreamSettings()
		if !found {
			ts = nil
		}
		return profiles.ViewerDefaults(global, debrid, ts)
	}
}

// openProfiles opens profiles.db and builds the profiles module on it (refactor step S-12): the
// file opens through internal/shared/sqlitex with profiles.db's options, the versioned migrations
// of the modules with tables in it run (profilesDBSchemas, refactor step S-20), and the module
// and core.NewApp share the handle, as the library module does. core.NewApp calls it
// (ConfigOptions.OpenProfiles) with its data dir, websocket event manager and logger.
func openProfiles(dataDir string, database *db.Database, ws events.WSEventManagerInterface, logger *zerolog.Logger) (*core.ProfilesParts, error) {
	path, err := profiles.ProfilesDBPath(dataDir)
	if err != nil {
		return nil, err
	}
	db, err := sqlitex.Open(path, profiles.ProfilesDBConnOptions())
	if err != nil {
		return nil, fmt.Errorf("profiles store: %w", err)
	}
	if err := sqlitex.Migrate(context.Background(), db.Gorm(), profilesDBSchemas(database)...); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("profiles store: %w", err)
	}
	m, err := profiles.New(profiles.Deps{Logger: logger, DB: db, Events: ws, Config: profiles.ConfigFrom(os.Getenv)})
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &core.ProfilesParts{
		Service:   m.Service(),
		DB:        db,
		Snapshots: catalog.NewMediaSnapshots(db),
		Lane:      m.Lane(),
		Tags:      m.Tags(),
		Viewers:   m.Viewers(),
		Settings:  m.Settings(),
		ProfileWS: m.ProfileWS,
		LaneWS:    m.LaneWS(),
		Module:    m,
		Close:     db.Close,
	}, nil
}

// profilesModuleOf returns the profiles module core.NewApp built through openProfiles (nil: none).
func profilesModuleOf(app *core.App) *profiles.Module {
	if app.ProfilesParts == nil {
		return nil
	}
	m, _ := app.ProfilesParts.Module.(*profiles.Module)
	return m
}

// profileListsOf returns the per-profile lists of core.App's profiles runtime (nil: none).
func profileListsOf(app *core.App) lists.Lists {
	if app.ProfilesRuntime == nil {
		return nil
	}
	return app.ProfilesRuntime.Router
}

// profilesPorts is what the profile endpoints need from the legacy code: the per-profile lists,
// the collection refresh, the server's AniList account (one-time import), the global settings and
// the client identity the legacy middleware resolves.
func profilesPorts(app *core.App, guards *security.Guards) profiles.Ports {
	return profiles.Ports{
		Lists:             func() lists.Lists { return profileListsOf(app) },
		RefreshCollection: func(ctx context.Context) { _, _ = app.RefreshAnimeCollectionCtx(ctx) },
		ServerAccountCollection: func(ctx context.Context) (*anilist.AnimeCollection, string, error) {
			return app.ServerAccountAnimeCollection(ctx)
		},
		GlobalSettings: func() (*models.Settings, error) { return app.Database.GetSettings() },
		// A new profile starts with the server's viewer settings (#101).
		ViewerDefaults: viewerDefaultsOf(app.Database),
		ClientID:       security.RequestClientID,
		ClientPlatform: security.RequestClientPlatform,
		TrustedHTTPS:   guards.RequestUsesTrustedHTTPS,
	}
}

// openCatalogCache opens the catalog module's cache for core.NewApp (ConfigOptions.CatalogCache).
// If catalog-cache.db can't be opened the server still starts, without it (network first).
func openCatalogCache(dataDir string) anilist.CatalogCache {
	cache, err := catalog.OpenCache(dataDir, log.Logger)
	if err != nil {
		log.Warn().Err(err).Msg("host: Could not open the catalog cache; AniList is asked first, as before")
		return nil // not a nil *catalog.Cache in the interface
	}
	return cache
}

// catalogCacheOf returns the catalog cache core.NewApp opened (nil: none).
func catalogCacheOf(app *core.App) *catalog.Cache {
	cache, _ := app.CatalogCache.(*catalog.Cache)
	return cache
}

// newContinuity builds the library module's watch history manager (refactor step S-17c).
// core.NewApp calls it with its file cache, logger and database when it builds the players that
// record the watch history, which are still legacy code.
func newContinuity(fileCacher *filecache.Cacher, logger *zerolog.Logger, database *db.Database, hooks hook.Manager, bus *eventbus.Bus) continuity.Manager {
	return library.NewContinuity(fileCacher, logger, database, hooks, bus)
}

// newReleases builds the releases module's services (refactor step S-14). core.NewApp calls it
// with its torrent search, metadata provider and an AniList platform (the playback one for the
// debrid client and torrent streaming, the app's one for the availability search), which are
// still legacy code.
func newReleases(deps core.ReleasesDeps) releasescontracts.Releases {
	return releases.New(releases.Deps{
		Logger:              deps.Logger,
		TorrentRepository:   deps.TorrentRepository,
		MetadataProviderRef: deps.MetadataProviderRef,
		PlatformRef:         deps.PlatformRef,
		HookManager:         deps.HookManager,
	})
}

// newEpisodeAvailability builds the releases module's episode availability monitor (S-14);
// core.NewApp gives it the search and the provider and stops it on shutdown.
func newEpisodeAvailability(
	search func(ctx context.Context, providerID string, media *anilist.BaseAnime, episodeNumber int) (bool, error),
	providerID func() (string, bool),
	onUpdated func(),
) core.EpisodeAvailability {
	return releases.NewEpisodeAvailability(search, providerID, onUpdated)
}

// newDebridProviders builds the debrid module's provider factory (refactor step S-13). core.NewApp
// calls it with its logger, database and the dummy provider's feature flag when it builds the
// debrid client, which is still legacy code; the bridge goes away when the client moves to the
// playback module (S-15) and gets the factory from host directly.
func newDebridProviders(logger *zerolog.Logger, database *db.Database, dummyEnabled bool) debridcontracts.ProviderFactory {
	return debrid.New(debrid.Deps{Logger: logger, Database: database, DummyEnabled: dummyEnabled}).Providers()
}

// newPlayback builds the playback module (refactor step S-15): the players and the debrid stream
// start. core.NewApp calls it (ConfigOptions.NewPlayback) with the legacy parts they still use, and
// keeps the module's parts.
func newPlayback(deps core.PlaybackDeps) *core.PlaybackParts {
	m := playback.New(playback.Deps{
		Logger:                 deps.Logger,
		WSEventManager:         deps.WSEventManager,
		PlayerWSEventManager:   deps.PlayerWSEventManager,
		Database:               deps.Database,
		TorrentRepository:      deps.TorrentRepository,
		ContinuityManager:      deps.ContinuityManager,
		MetadataProviderRef:    deps.MetadataProviderRef,
		PlatformRef:            deps.PlatformRef,
		IsOfflineRef:           deps.IsOfflineRef,
		RefreshAnimeCollection: deps.RefreshAnimeCollection,
		HMACTokenFunc:          deps.HMACTokenFunc,
		Providers:              deps.Providers,
		FileCacher:             deps.FileCacher,
		TrackProbeCacheDir:     deps.TrackProbeCacheDir,
		DataDir:                deps.DataDir,
		Releases:               deps.Releases,
		Viewers:                deps.Viewers,
		Lane:                   deps.Lane,
		HookManager:            deps.HookManager,
		Bus:                    deps.Bus,
	})
	return &core.PlaybackParts{
		DebridClient:             m.DebridClient(),
		VideoCore:                m.VideoCore(),
		Coordinator:              m.Coordinator(),
		DirectStreams:            m.DirectStreams(),
		Transcoder:               m.Transcoder(),
		InitializeDebridProvider: m.InitializeDebridProvider,
		DebridSettings:           m.DebridSettings,
		Close:                    m.Close,
		InstallViewerSessions:    m.InstallViewerSessions,
		StartPlaylists: func(deps core.PlaylistDeps) {
			m.StartPlaylists(deps.TorrentstreamRepository, deps.Playlists)
		},
		Module: m,
	}
}

// newExtensions builds the extensions module (refactor step S-18b): the hook manager, the extension
// bank and the extension repository. core.NewApp calls it (ConfigOptions.NewExtensions) with its
// extension folder, websocket events, file cache and the server's event bus, and keeps the
// module's parts (with the bank and the hook manager, which core shares with legacy code).
func newExtensions(deps core.ExtensionsDeps) *core.ExtensionsParts {
	m := extensions.New(extensions.Deps{
		Logger:         deps.Logger,
		ExtensionDir:   deps.ExtensionDir,
		WSEventManager: deps.WSEventManager,
		FileCacher:     deps.FileCacher,
		Bus:            deps.Bus,
	})
	return &core.ExtensionsParts{
		Repository:       m.Repository(),
		ExtensionBankRef: m.ExtensionBankRef(),
		HookManager:      m.HookManager(),
		SetPluginModules: func(modules core.PluginModules) {
			m.SetPluginModules(pluginModules(modules))
		},
		Module: m,
	}
}

// pluginModules passes core's modules for the plugin API on to the extensions module, field by
// field (core can't name the module's types, and the module can't import core).
func pluginModules(c core.PluginModules) extensions.PluginModules {
	return extensions.PluginModules{
		IsOfflineRef:                    c.IsOfflineRef,
		Database:                        c.Database,
		AnimeLibraryPaths:               c.AnimeLibraryPaths,
		AnilistPlatformRef:              c.AnilistPlatformRef,
		AnilistTransport:                c.AnilistTransport,
		MetadataProviderRef:             c.MetadataProviderRef,
		WSEventManager:                  c.WSEventManager,
		TorrentRepository:               c.TorrentRepository,
		DebridClientRepository:          c.DebridClientRepository,
		DebridSettings:                  c.DebridSettings,
		ContinuityManager:               c.ContinuityManager,
		FileCacher:                      c.FileCacher,
		MediastreamRepository:           c.MediastreamRepository,
		TorrentstreamRepository:         c.TorrentstreamRepository,
		FillerManager:                   c.FillerManager,
		VideoCore:                       c.VideoCore,
		MediacoreCoordinator:            c.MediacoreCoordinator,
		DirectStreamManager:             c.DirectStreamManager,
		OnRefreshAnilistAnimeCollection: c.OnRefreshAnilistAnimeCollection,
		OnRefreshAnilistMangaCollection: c.OnRefreshAnilistMangaCollection,
		ProfileContext:                  c.ProfileContext,
		ProfileContextFor:               c.ProfileContextFor,
		Auth:                            extensions.PluginAuthActions{Login: c.Auth.Login, Logout: c.Auth.Logout},
		Anilist: extensions.PluginAnilistActions{
			UseOfficialClient: c.Anilist.UseOfficialClient,
			UseCustomClient:   c.Anilist.UseCustomClient,
		},
		Settings: extensions.PluginSettingsActions{
			OnSaved:              c.Settings.OnSaved,
			OnMediastreamSaved:   c.Settings.OnMediastreamSaved,
			OnTorrentstreamSaved: c.Settings.OnTorrentstreamSaved,
			OnDebridSaved:        c.Settings.OnDebridSaved,
		},
		Extensions: extensions.PluginExtensionActions{
			SetDisabled: c.Extensions.SetDisabled,
			GetName:     c.Extensions.GetName,
		},
	}
}

// extensionsModuleOf returns the extensions module core.NewApp built through newExtensions (nil:
// none).
func extensionsModuleOf(app *core.App) *extensions.Module {
	parts := app.ExtensionsParts()
	if parts == nil {
		return nil
	}
	m, _ := parts.Module.(*extensions.Module)
	return m
}

// extensionsPorts is what the extension routes need from the legacy code: the privileged access
// check, the request's client id and the "ManageExtensions" feature (read on every request, as
// the legacy handlers did).
func extensionsPorts(app *core.App, guards *security.Guards) extensions.Ports {
	return extensions.Ports{
		PrivilegedExtensionManagementGuard: guards.GuardPrivilegedExtensionManagement,
		ContextClientID:                    guards.ContextClientID,
		ManageExtensionsDisabled:           func() bool { return app.FeatureManager.IsDisabled(features.ManageExtensions) },
	}
}

// playbackModuleOf returns the playback module core.NewApp built through newPlayback (nil: none).
func playbackModuleOf(app *core.App) *playback.Module {
	parts := app.PlaybackParts()
	if parts == nil {
		return nil
	}
	m, _ := parts.Module.(*playback.Module)
	return m
}

// playbackPorts is what the playback module's routes need from the legacy code: the viewer
// sessions, the requesting profile's collection, the AniList platform, the client identity the
// legacy middleware resolves, marking an entry as watching, and the direct stream routes' access
// checks and local files.
func playbackPorts(app *core.App, guards *security.Guards, thermometer *thermal.Shared) playback.Ports {
	return playback.Ports{
		Viewers: app.ViewerSessions,
		AnimeCollection: func(ctx context.Context) (*anilist.AnimeCollection, error) {
			return app.GetAnimeCollectionCtx(ctx, false)
		},
		// Read on every call: the active platform changes with the AniList login.
		Platform:          app.AnilistPlatformRef.Get,
		RefreshCollection: func(ctx context.Context) { _, _ = app.RefreshAnimeCollectionCtx(ctx) },
		OnPlaying:         app.OnDirectSessionPlaying,
		ClientID:          security.RequestClientID,
		PresentedClientID: security.RequestPresentedClientID,
		ClientPlatform:    security.RequestClientPlatform,
		Network:           security.RequestNetwork,
		Thermometer:       thermometer,
		// The direct stream routes' access checks and the library's local files (S-15 (d)).
		MediaConsumptionGuard:     guards.GuardMediaConsumption,
		MediaConsumptionDenied:    guards.MediaConsumptionDenied,
		StrictFilesystemPathGuard: guards.GuardStrictFilesystemPath,
		LocalFiles: func() ([]*localfile.LocalFile, error) {
			lfs, _, err := db_bridge.GetLocalFiles(app.Database)
			return lfs, err
		},
		// Garceslab Anime (#76): the profile's "prepare the next episode" preference (on when unset).
	}
}

// profileSettingsOf returns the per-profile settings store (nil: none).
func profileSettingsOf(app *core.App) playerPrefsReader {
	if app.ProfilesParts == nil || app.ProfilesParts.Settings == nil {
		return nil
	}
	return app.ProfilesParts.Settings
}
