package core

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"seanime/internal/catalog/anilist_platform"
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/catalog/anilistcache"
	"seanime/internal/catalog/fillermanager"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/constants"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/doh"
	"seanime/internal/events"
	anime "seanime/internal/library/entries"
	"seanime/internal/library_explorer"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	debrid "seanime/internal/modules/debrid/contracts"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/modules/extensions/contracts/hook"
	continuity "seanime/internal/modules/library/contracts/continuity"
	playback "seanime/internal/modules/playback/contracts"
	profiles "seanime/internal/modules/profiles/contracts"
	releases "seanime/internal/modules/releases/contracts"
	"seanime/internal/modules/system/contracts/features"
	"seanime/internal/player"
	"seanime/internal/shared/eventbus"
	"seanime/internal/shared/secretfile"
	"seanime/internal/torrents/torrent"
	"seanime/internal/torrentstream"
	"seanime/internal/updater"
	"seanime/internal/user"
	"seanime/internal/util"
	"seanime/internal/util/filecache"
	"seanime/internal/util/result"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/rs/zerolog"
)

type (
	// EpisodeAvailability is the releases module's episode availability monitor (S-14): it adds
	// the "available / waiting / checking" status to recent episodes and checks them in the
	// background until Stop.
	EpisodeAvailability interface {
		WithEpisodes([]*anime.Episode) []*anime.Episode
		Stop()
	}

	App struct {
		// Core
		Config   *Config
		Database *db.Database
		Logger   *zerolog.Logger

		// Torrent and debrid services
		TorrentRepository *torrent.Repository
		// DebridClientRepository is the playback module's debrid client (refactor step S-15; nil
		// without ConfigOptions.NewPlayback, which only tests leave out).
		DebridClientRepository playback.DebridClient

		// API clients and providers
		AnilistClientRef    *util.Ref[anilist.AnilistClient]
		AnilistPlatformRef  *util.Ref[platform.Platform]
		MetadataProviderRef *util.Ref[metadata_provider.Provider]
		// The process-wide AniList state (S-17b): one request provider and rate limit for
		// every AniList client, one health state for every AniList cache layer.
		AnilistTransport *anilistapi.Transport
		AnilistHealth    *anilistcache.Health
		// CatalogCache is the catalog module's cache-first cache in front of every AniList
		// cache layer (ConfigOptions.CatalogCache; nil: none). internal/host gives it to the
		// catalog module, which runs its cleanup and closes it.
		CatalogCache anilist.CatalogCache

		// Library
		FillerManager       *fillermanager.FillerManager
		episodeAvailability EpisodeAvailability

		// Real-time communication
		WSEventManager *events.WSEventManager

		// Extensions
		// ExtensionRepository is the extensions module's repository (refactor step S-18b).
		ExtensionRepository extension.Repository
		ExtensionBankRef    *util.Ref[extension.UnifiedBank]

		// Streaming
		DirectStreamManager     player.DirectStreams
		MediastreamRepository   player.Transcoder // the playback module's transcoder (S-15 (d))
		TorrentstreamRepository *torrentstream.Repository

		// Players
		VideoCore            player.VideoCore
		MediacoreCoordinator player.Coordinator

		// Manga services

		// Offline and local account
		// ServerLocalAccountCollection reads the anime collection of Seanime's "no account" mode from
		// the parked offline database, for the profile importer ("server-local-account"). nil: none.
		ServerLocalAccountCollection func() (*anilist.AnimeCollection, bool)

		// Utilities
		FileCacher  *filecache.Cacher
		Updater     *updater.Updater
		SelfUpdater *updater.SelfUpdater

		// Integrations

		// Continuity and sync
		ContinuityManager continuity.Manager

		// Lifecycle management
		Cleanups                        []func() // run when the server stops, last added first (#325)
		cleanupsMu                      sync.Mutex
		background                      backgroundWork // RunInBackground's work, waited for on stop (#325)
		OnRefreshAnilistCollectionFuncs *result.Map[string, func()]
		OnFlushLogs                     func()

		// Configuration and feature flags
		FeatureFlags   features.FeatureFlags
		FeatureManager *features.FeatureManager
		// The settings in use, read by requests while a settings save replaces them (#318):
		// read them with Settings() and SecondarySettings().
		settings          atomic.Pointer[models.Settings]
		secondarySettings secondarySettingsRefs

		// Metadata
		Version string
		// totalLibrarySize is written by UpdateLibrarySize while requests read it: read it
		// with LibrarySize (Garceslab Anime: it was a plain field, a data race).
		totalLibrarySize atomic.Uint64
		// libraryDir is the library folder in use, replaced by every settings save while the
		// tray icon reads it: read it with LibraryDir (#331, it was a plain field).
		libraryDir       atomic.Pointer[string]
		AnilistCacheDir  string
		IsDesktopSidecar bool
		Flags            SeanimeFlags

		// Internal state
		// user is replaced by an AniList login, logout or refresh while requests read it: read
		// it with GetUser (Garceslab Anime: it was a plain field, a data race).
		user            atomic.Pointer[user.User]
		previousVersion string
		moduleMu        sync.Mutex
		// serverReady is set by the AniList refresh's goroutine while /status reads it: read
		// it with ServerReady (Garceslab Anime: it was a plain exported field, a data race).
		serverReady          atomic.Bool
		isOfflineRef         *util.Ref[bool]
		ServerPasswordHash   string
		ClientIdentitySecret string
		logoutInProgress     atomic.Bool

		// torrentstreamCleanupOnce adds the torrent streaming shutdown to the cleanups once, not
		// once per torrent streaming settings save (#331).
		torrentstreamCleanupOnce sync.Once

		// Plugin system
		HookManager hook.Manager

		// Features (the playlist manager is the playback module's since refactor step S-15 (d):
		// core starts it through PlaybackParts.StartPlaylists)
		LibraryExplorer *library_explorer.LibraryExplorer

		// Show this version's tour on the frontend
		// Hydrated by migrations.go when there's a version change
		ShowTour string

		// profiles-hook: local profiles manager (profiles.db; nil without profiles, mobile/)
		Profiles profiles.Service
		// profiles-hook: the profiles module's parts (internal/host builds them, S-12)
		ProfilesParts *ProfilesParts
		// profiles-hook: router platform, playback lane, per-profile settings/history (nil in offline mode)
		ProfilesRuntime *ProfilesRuntime

		// Playlists saves the playlists (the library module's queries; nil without
		// ConfigOptions.NewPlaylists, mobile/).
		Playlists anime.PlaylistStore

		// newDebridProviders builds the debrid client's provider factory
		// (ConfigOptions.DebridProviders; nil: none).
		newDebridProviders func(logger *zerolog.Logger, database *db.Database, dummyEnabled bool) debrid.ProviderFactory
		// newContinuity builds the watch history manager (ConfigOptions.NewContinuity; nil: none).
		newContinuity func(fileCacher *filecache.Cacher, logger *zerolog.Logger, database *db.Database, hooks hook.Manager, bus *eventbus.Bus) continuity.Manager
		// newReleases and newEpisodeAvailability build the releases module's services
		// (ConfigOptions.NewReleases and NewEpisodeAvailability; nil: none).
		newReleases func(deps ReleasesDeps) releases.Releases
		// playbackReleases are the releases services of the debrid client and torrent
		// streaming, on the playback platform (nil: none, mobile/).
		playbackReleases       releases.Releases
		newEpisodeAvailability NewEpisodeAvailabilityFunc
		// newPlayback builds the playback module (ConfigOptions.NewPlayback; nil: none) and
		// playbackParts are its parts (nil: none).
		newPlayback   func(deps PlaybackDeps) *PlaybackParts
		playbackParts *PlaybackParts
		// eventBus is the server's event bus between modules (internal/shared/eventbus), created
		// here because the extension bank, built during NewApp, sends its change notices through
		// it (refactor step S-18b (c)); internal/host gives it to the modules and closes it on
		// shutdown (EventBus).
		eventBus *eventbus.Bus
		// extensionsParts are the extensions module's parts (ConfigOptions.NewExtensions,
		// refactor step S-18b).
		extensionsParts *ExtensionsParts
	}
)

// newPlaylists builds the playlist queries with the constructor internal/host passes (nil: none).
func newPlaylists(build func(database *db.Database) anime.PlaylistStore, database *db.Database) anime.PlaylistStore {
	if build == nil {
		return nil
	}
	return build(database)
}

func (a *App) WithEpisodeAvailability(episodes []*anime.Episode) []*anime.Episode {
	if a.episodeAvailability == nil { // no monitor (mobile/): no status
		return episodes
	}
	return a.episodeAvailability.WithEpisodes(episodes)
}

// NewApp creates a new server instance
func NewApp(configOpts *ConfigOptions, selfupdater *updater.SelfUpdater) *App {

	var app *App

	// Initialize logger with predefined format
	logger := util.NewLogger()

	// The event bus between modules (internal/host closes it on shutdown, after the modules).
	eventBus := eventbus.New(*logger)

	// Log application version, OS, architecture and system info
	logger.Info().Msgf("app: Garceslab Anime %s (based on Seanime %s-%s)", constants.GarceslabVersion, constants.Version, constants.VersionName)
	logger.Info().Msgf("app: OS: %s", runtime.GOOS)
	logger.Info().Msgf("app: Arch: %s", runtime.GOARCH)
	logger.Info().Msgf("app: Processor count: %d", runtime.NumCPU())

	// Store current version to detect version changes
	previousVersion := constants.Version

	// Add callback to track version changes
	configOpts.OnVersionChange = append(configOpts.OnVersionChange, func(oldVersion string, newVersion string) {
		logger.Info().Str("prev", oldVersion).Str("current", newVersion).Msg("app: Version change detected")
		previousVersion = oldVersion
	})

	// Initialize configuration with provided options
	// Creates config directory if it doesn't exist
	cfg, err := NewConfig(configOpts, logger)
	if err != nil {
		logger.Fatal().Err(err).Msgf("app: Failed to initialize config")
	}

	// Offline mode is parked (internal/parked/offline): the setting is ignored.
	if cfg.Server.Offline {
		logger.Warn().Msg("app: \"offline = true\" is ignored: offline mode is parked in Garceslab Anime, the server runs online")
		cfg.Server.Offline = false
	}

	// Compute SHA-256 hash of the server password
	serverPasswordHash := ""
	if cfg.Server.Password != "" {
		serverPasswordHash = util.HashSHA256Hex(cfg.Server.Password)
	}

	// Create logs directory if it doesn't exist
	_ = os.MkdirAll(cfg.Logs.Dir, 0755)

	// Start background process to trim log files
	go TrimLogEntries(cfg.Logs.Dir, logger)

	logger.Info().Msgf("app: Data directory: %s", cfg.Data.AppDataDir)

	// Garceslab Anime (#397): the secret that signs the client ids' proofs is kept in the data
	// directory, so the proofs still verify after a restart (it was new on every start).
	clientIdentitySecret, secretErr := secretfile.LoadOrCreate(cfg.Data.AppDataDir, "client-identity.secret")
	if secretErr != nil {
		logger.Error().Err(secretErr).Msg("app: Could not keep the client identity secret; using one for this run only")
		clientIdentitySecret = util.GenerateCryptoID()
	}
	logger.Info().Msgf("app: Working directory: %s", cfg.Data.WorkingDir)

	// Log if running in desktop sidecar mode
	if configOpts.Flags.IsDesktopSidecar {
		logger.Info().Msg("app: Desktop sidecar mode enabled")
	}

	// Initialize database connection
	database, err := configOpts.OpenDatabase(cfg.Data.AppDataDir, cfg.Database.Name, logger, db.Options{
		SettingsStore:            configOpts.Settings.App,
		DebridSettingsStore:      configOpts.Settings.Debrid,
		DummyDebridSettingsStore: configOpts.Settings.DummyDebrid,
		MediastreamSettingsStore: configOpts.Settings.Mediastream,
	})
	if err != nil {
		logger.Fatal().Err(err).Msgf("app: Failed to initialize database")
	}

	HandleNewDatabaseEntries(database, logger)

	// Clean up old database entries using the cleanup manager to prevent concurrent access issues
	database.RunDatabaseCleanup() // Remove old entries from all tables sequentially

	// Get Anilist token from database if available
	anilistToken := database.GetAnilistToken()
	if profilesPlatformEnabled(cfg) {
		anilistToken = "" // profiles-hook: AniList is only used anonymously (the token stays in the db for the one-time import)
	}

	anilistCacheDir := filepath.Join(cfg.Cache.Dir, "anilist")

	// The process-wide AniList state, shared by every AniList client and cache layer. The
	// health check loops run for the life of the process.
	anilistTransport := anilistapi.NewTransport()
	anilistHealth := anilistcache.NewHealth()
	anilistHealth.Start()
	// The catalog cache goes in before the first cache layer is built (the platform below).
	var catalogCache anilist.CatalogCache
	if open := configOpts.CatalogCache; open != nil {
		catalogCache = open(cfg.Data.AppDataDir)
		anilistHealth.UseCatalogCache(catalogCache)
	}

	// Initialize Anilist API client with the token
	// If the token is empty, the client will not be authenticated
	anilistCW := anilistapi.NewAnilistClient(anilistTransport, anilistToken, anilistCacheDir)
	anilistCWRef := util.NewRef[anilist.AnilistClient](anilistCW)

	// Initialize WebSocket event manager for real-time communication
	wsEventManager := events.NewWSEventManager(logger)

	// profiles-hook: open profiles.db and build the profiles module (fails startup if foreign
	// keys are off; internal/host's hook, refactor step S-12)
	profilesParts := openProfiles(configOpts.OpenProfiles, cfg, database, wsEventManager, logger)
	var profilesService profiles.Service
	if profilesParts != nil {
		profilesService = profilesParts.Service
	}

	// Exit if no WebSocket connections in desktop sidecar mode
	if configOpts.Flags.IsDesktopSidecar {
		wsEventManager.ExitIfNoConnsAsDesktopSidecar()
	}

	// Initialize DNS-over-HTTPS service in background
	go doh.HandleDoH(cfg.Server.DoHUrl, logger)

	// Initialize file cache system for media and metadata
	fileCacher, err := filecache.NewCacher(cfg.Cache.Dir)
	if err != nil {
		logger.Fatal().Err(err).Msgf("app: Failed to initialize file cacher")
	}

	// Initialize extension repository (the extensions module's, refactor step S-18b)
	if configOpts.NewExtensions == nil {
		logger.Fatal().Msg("app: No extensions module (core.ConfigOptions.NewExtensions)")
	}
	extensionsParts := configOpts.NewExtensions(ExtensionsDeps{
		Logger:         logger,
		ExtensionDir:   cfg.Extensions.Dir,
		WSEventManager: wsEventManager,
		FileCacher:     fileCacher,
		Bus:            eventBus,
	})
	extensionRepository := extensionsParts.Repository

	// The hook manager of the plugin event system: the extensions module's (refactor step S-18b
	// (d)), passed to everything that triggers a hook.
	hookManager := extensionsParts.HookManager
	if hookManager == nil {
		logger.Fatal().Msg("app: The extensions module has no hook manager (core.ExtensionsParts.HookManager)")
	}

	// The extension bank, shared across modules: the extensions module's (refactor step S-18b (c)),
	// with its change notices on the event bus.
	extensionBankRef := extensionsParts.ExtensionBankRef
	if extensionBankRef == nil {
		logger.Fatal().Msg("app: The extensions module has no extension bank (core.ExtensionsParts.ExtensionBankRef)")
	}

	// Get anime library paths for plugin context (the extensions module's plugin app context,
	// refactor step S-18b: given once the module exists)
	animeLibraryPaths, _ := database.GetAllLibraryPathsFromSettings()
	extensionsParts.SetPluginModules(PluginModules{
		Database:          database,
		AnimeLibraryPaths: &animeLibraryPaths,
	})

	// Initialize metadata provider for media information
	metadataProvider := metadata_provider.NewProvider(&metadata_provider.NewProviderImplOptions{
		Logger:           logger,
		FileCacher:       fileCacher,
		Database:         database,
		ExtensionBankRef: extensionBankRef,
		HookManager:      hookManager,
	})

	// Set initial metadata provider (will change if offline mode is enabled)
	activeMetadataProvider := metadataProvider

	// Initialize Anilist platform
	anilistPlatform := anilist_platform.NewAnilistPlatformWithHooks(hookManager, anilistHealth, anilistCWRef, extensionBankRef, logger, database, func() {
		if app != nil {
			app.LogoutFromAnilist()
		}
	})

	activePlatformRef := util.NewRef[platform.Platform](anilistPlatform)
	metadataProviderRef := util.NewRef[metadata_provider.Provider](activeMetadataProvider)

	// Offline mode (the offline and "no account" simulated platforms, local.db) is parked
	// (internal/parked/offline): "offline = true" in the config is ignored (see NewApp's start),
	// and the profiles platform below always replaces the AniList platform.

	// profiles-hook: route every platform call to the local platform of the request's profile
	var profilesRuntime *ProfilesRuntime
	if profilesPlatformEnabled(cfg) && profilesParts != nil && configOpts.NewProfileLists != nil {
		profilesRuntime = newProfilesRuntime(hookManager, profilesParts, database, extensionBankRef, anilistTransport, anilistHealth, anilistCacheDir, logger,
			configOpts.NewProfileHistory, configOpts.NewProfileLists)
		activePlatformRef.Set(profilesRuntime.Router)
		// Plugins act on behalf of the profile that owns the playback they react to
		// (viewer session or relayed lane, profiles_attribution.go), or none.
		extensionsParts.SetPluginModules(PluginModules{
			ProfileContext:    profilesRuntime.PluginProfileContext,
			ProfileContextFor: profilesRuntime.PlaybackProfileContext,
		})
		logger.Info().Msg("app: Using the local profiles platform")
	}

	isOfflineRef := util.NewRef(false)

	// Update plugin context with new modules
	extensionsParts.SetPluginModules(PluginModules{
		IsOfflineRef:        isOfflineRef,
		AnilistPlatformRef:  activePlatformRef,
		AnilistTransport:    anilistTransport,
		WSEventManager:      wsEventManager,
		MetadataProviderRef: metadataProviderRef,
	})

	// Create the main app instance with initialized components
	var serverLocalAccountCollection func() (*anilist.AnimeCollection, bool)
	if read := configOpts.ServerLocalAccountCollection; read != nil {
		offlineDir := cfg.Offline.Dir
		serverLocalAccountCollection = func() (*anilist.AnimeCollection, bool) { return read(offlineDir) }
	}

	app = &App{
		ServerLocalAccountCollection:    serverLocalAccountCollection,
		newDebridProviders:              configOpts.DebridProviders,
		newContinuity:                   configOpts.NewContinuity,
		newReleases:                     configOpts.NewReleases,
		newEpisodeAvailability:          configOpts.NewEpisodeAvailability,
		newPlayback:                     configOpts.NewPlayback,
		Playlists:                       newPlaylists(configOpts.NewPlaylists, database),
		Config:                          cfg,
		Flags:                           configOpts.Flags,
		FeatureManager:                  features.NewFeatureManager(logger, configOpts.Flags.DisableFeatures, configOpts.Flags.LockDown),
		Database:                        database,
		AnilistClientRef:                anilistCWRef,
		AnilistPlatformRef:              activePlatformRef,
		AnilistTransport:                anilistTransport,
		AnilistHealth:                   anilistHealth,
		CatalogCache:                    catalogCache,
		WSEventManager:                  wsEventManager,
		AnilistCacheDir:                 anilistCacheDir,
		Logger:                          logger,
		Version:                         constants.Version,
		Updater:                         updater.New(constants.Version, logger, wsEventManager),
		FileCacher:                      fileCacher,
		MetadataProviderRef:             metadataProviderRef,
		ExtensionRepository:             extensionRepository,
		eventBus:                        eventBus,
		extensionsParts:                 extensionsParts,
		ExtensionBankRef:                extensionBankRef,
		TorrentRepository:               nil, // Initialized in App.initModulesOnce
		FillerManager:                   nil, // Initialized in App.initModulesOnce
		episodeAvailability:             nil, // Initialized in App.initModulesOnce
		MediastreamRepository:           nil, // Initialized in App.initModulesOnce
		TorrentstreamRepository:         nil, // Initialized in App.initModulesOnce
		ContinuityManager:               nil, // Initialized in App.initModulesOnce
		DebridClientRepository:          nil, // Initialized in App.initModulesOnce
		DirectStreamManager:             nil, // Initialized in App.initModulesOnce
		VideoCore:                       nil, // Initialized in App.initModulesOnce
		MediacoreCoordinator:            nil, // Initialized in App.initModulesOnce
		LibraryExplorer:                 nil, // Initialized in App.initModulesOnce
		previousVersion:                 previousVersion,
		FeatureFlags:                    NewFeatureFlags(cfg, logger),
		IsDesktopSidecar:                configOpts.Flags.IsDesktopSidecar,
		SelfUpdater:                     selfupdater,
		moduleMu:                        sync.Mutex{},
		OnRefreshAnilistCollectionFuncs: result.NewMap[string, func()](),
		HookManager:                     hookManager,
		isOfflineRef:                    isOfflineRef,
		ServerPasswordHash:              serverPasswordHash,
		ClientIdentitySecret:            clientIdentitySecret,
		Profiles:                        profilesService, // profiles-hook
		ProfilesParts:                   profilesParts,   // profiles-hook
		ProfilesRuntime:                 profilesRuntime, // profiles-hook
	}

	// Garceslab Anime (#325): the cleanups run last added first, so profiles.db, added first,
	// closes after everything added later is done with it: the playback module's Close (the media
	// core's last progress and watch history saves), added in initModulesOnce, and the profiles
	// runtime's background work just below.
	if profilesParts != nil && profilesParts.Close != nil {
		app.AddCleanupFunction(func() { _ = profilesParts.Close() }) // profiles-hook
	}
	// Garceslab Anime (#315): the profiles runtime's background work (the mark watching when a
	// device's player opens an episode) writes to profiles.db, so it is stopped and waited for,
	// at most profilesShutdownTimeout, before profiles.db closes.
	if profilesRuntime != nil {
		app.AddCleanupFunction(func() {
			ctx, cancel := context.WithTimeout(context.Background(), profilesShutdownTimeout)
			defer cancel()
			_ = profilesRuntime.Shutdown(ctx)
		})
	}
	// Garceslab Anime: stop the extension repository's background update check.
	app.AddCleanupFunction(extensionRepository.Close)
	// Garceslab Anime (#118): stop the background work of the AniList cache layers on stop and
	// restart (self-update), so the old app doesn't keep syncing queued list updates next to
	// the new one. Platforms switched later are closed by UpdatePlatform; Close is idempotent.
	app.AddCleanupFunction(func() {
		anilistPlatform.Close()
		if p := app.AnilistPlatformRef.Get(); p != nil {
			p.Close()
		}
		if profilesRuntime != nil {
			profilesRuntime.Close()
		}
	})
	// Garceslab Anime (#325): wait for the work the handlers start with RunInBackground (the
	// first setup's streaming settings saves) after the modules stop, before the AniList cache
	// layers and the databases close.
	app.AddCleanupFunction(func() {
		ctx, cancel := context.WithTimeout(context.Background(), backgroundShutdownTimeout)
		defer cancel()
		_ = app.ShutdownBackground(ctx)
	})

	app.setPluginModules(PluginModules{
		Auth: PluginAuthActions{
			Login: app.LoginToAnilist,
			Logout: func() error {
				app.LogoutFromAnilist()
				return nil
			},
		},
		Anilist: PluginAnilistActions{
			UseOfficialClient: app.UseOfficialAnilistClient,
			UseCustomClient:   app.UseCustomAnimeClient,
		},
		Settings: PluginSettingsActions{
			OnSaved: func(settings *models.Settings) {
				app.WSEventManager.SendEvent("settings", settings.ForClient()) // never the passwords or API keys (#288)
				app.InitOrRefreshModules()
				app.WSEventManager.SendEvent(events.SettingsChanged, nil)
			},
			OnMediastreamSaved: func(_ *models.MediastreamSettings) {
				app.InitOrRefreshMediastreamSettings()
				app.WSEventManager.SendEvent(events.SettingsChanged, nil)
			},
			OnTorrentstreamSaved: func(_ *models.TorrentstreamSettings) {
				app.InitOrRefreshTorrentstreamSettings()
				app.WSEventManager.SendEvent(events.SettingsChanged, nil)
			},
			OnDebridSaved: func(_ *models.DebridSettings) {
				app.InitOrRefreshDebridSettings()
				app.WSEventManager.SendEvent(events.SettingsChanged, nil)
			},
		},
		Extensions: PluginExtensionActions{
			SetDisabled: app.ExtensionRepository.SetExternalExtensionDisabled,
			GetName:     app.ExtensionRepository.GetExtensionName,
		},
	})

	app.SyncSecurityConfig()

	if cfg.Server.SecureMode != "" {
		app.SetSecureMode(cfg.Server.SecureMode, false)
		logger.Warn().Str("mode", cfg.Server.SecureMode).Msg("app: Secure mode configured")
	}

	// Run database migrations if version has changed
	app.runMigrations()

	// Initialize modules that only need to be initialized once
	app.initModulesOnce()

	app.setPluginModules(PluginModules{
		ContinuityManager:       app.ContinuityManager,
		FileCacher:              app.FileCacher,
		TorrentRepository:       app.TorrentRepository,
		DebridClientRepository:  app.DebridClientRepository,
		DebridSettings:          app.debridSettings(),
		MediastreamRepository:   app.MediastreamRepository,
		TorrentstreamRepository: app.TorrentstreamRepository,
	})

	if !app.IsOffline() {
		go app.Updater.FetchAnnouncements()
	}

	// Initialize all modules that depend on settings
	app.InitOrRefreshModules()

	// Load custom source extensions before fetching AniList data
	LoadCustomSourceExtensions(extensionRepository)

	// Initialize Anilist data if not in offline mode
	if !app.IsOffline() {
		app.InitOrRefreshAnilistData()
	} else {
		app.serverReady.Store(true)
	}

	// Load the other extensions asynchronously
	go LoadExtensions(extensionRepository, logger, cfg)

	// Initialize mediastream settings (for streaming media)
	app.InitOrRefreshMediastreamSettings()

	// Initialize torrentstream settings (for torrent streaming)
	app.InitOrRefreshTorrentstreamSettings()

	// Initialize dummy debrid settings before debrid providers can use them
	app.InitOrRefreshDummyDebridSettings()

	// Initialize debrid settings (for debrid services)
	app.InitOrRefreshDebridSettings()

	// Run one-time initialization actions
	app.performActionsOnce()

	return app
}

func (a *App) IsOffline() bool {
	return a.isOfflineRef.Get()
}

func (a *App) IsOfflineRef() *util.Ref[bool] {
	return a.isOfflineRef
}

// AddCleanupFunction adds f to the work done when the server stops. Cleanup runs the functions
// last added first, like defer: add a function that closes something before the functions of
// the parts that use it, so it runs after them.
func (a *App) AddCleanupFunction(f func()) {
	a.cleanupsMu.Lock()
	a.Cleanups = append(a.Cleanups, f)
	a.cleanupsMu.Unlock()
}
func (a *App) AddOnRefreshAnilistCollectionFunc(key string, f func()) {
	if key == "" {
		return
	}
	a.OnRefreshAnilistCollectionFuncs.Set(key, f)
}

// Cleanup runs the cleanup functions, last added first (#325): the modules, built after the
// app, stop before the databases NewApp opened close. Before, they ran first added first, and
// profiles.db closed before the playback module's Close finished its last progress save.
func (a *App) Cleanup() {
	a.cleanupsMu.Lock()
	cleanups := slices.Clone(a.Cleanups)
	a.cleanupsMu.Unlock()
	for _, f := range slices.Backward(cleanups) {
		f()
	}
}
