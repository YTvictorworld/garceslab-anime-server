package core

import (
	"errors"
	"path/filepath"
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/catalog/fillermanager"
	"seanime/internal/database/db"
	"seanime/internal/database/db_bridge"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/library_explorer"
	debrid "seanime/internal/modules/debrid/contracts"
	continuity "seanime/internal/modules/library/contracts/continuity"
	releases "seanime/internal/modules/releases/contracts"
	"seanime/internal/notifier"
	"seanime/internal/player"
	"seanime/internal/releases/localfile"
	"seanime/internal/shared/eventbus"
	"seanime/internal/shared/logging"
	"seanime/internal/torrents/torrent"
	"seanime/internal/torrentstream"
	"seanime/internal/user"
	"seanime/internal/util"

	"github.com/cli/browser"
	"github.com/rs/zerolog"
)

// initModulesOnce will initialize modules that need to persist.
// This function is called once after the App instance is created.
// The settings of these modules will be set/refreshed in InitOrRefreshModules.
func (a *App) initModulesOnce() {

	_, _ = util.InitIOSDocumentsDir()

	a.setPluginModules(PluginModules{
		OnRefreshAnilistAnimeCollection: func() {
			if a.ProfilesRuntime != nil { // profiles-hook: the profile the plugin acts for
				_, _ = a.RefreshAnimeCollectionCtx(a.ProfilesRuntime.PluginProfileContext())
				return
			}
			_, _ = a.RefreshAnimeCollection()
		},
		OnRefreshAnilistMangaCollection: func() {
			_, _ = a.RefreshMangaCollection()
		},
	})

	// +---------------------+
	// |       Filler        |
	// +---------------------+

	a.FillerManager = fillermanager.New(&fillermanager.NewFillerManagerOptions{
		DB:          a.Database,
		Logger:      a.Logger,
		HookManager: a.HookManager,
	})

	a.setPluginModules(PluginModules{
		FillerManager: a.FillerManager,
	})

	// +---------------------+
	// |     Continuity      |
	// +---------------------+

	// The library module's watch history manager (refactor step S-17c), built by internal/host.
	if a.newContinuity != nil {
		a.ContinuityManager = a.newContinuity(a.FileCacher, a.Logger, a.Database, a.HookManager, a.eventBus) // Garceslab Anime: the bus for the episode progress events
	}

	// +---------------------+
	// | Torrent Repository  |
	// +---------------------+

	a.TorrentRepository = torrent.NewRepository(&torrent.NewRepositoryOptions{
		Logger:              a.Logger,
		MetadataProviderRef: a.MetadataProviderRef,
		ExtensionBankRef:    a.ExtensionBankRef,
		HookManager:         a.HookManager,
	})

	// The releases module (S-14): the playback modules' auto-selects and file analysis use the
	// playback platform (profiles-hook); the availability search uses the app's platform.
	a.playbackReleases = a.buildReleases(a.playbackPlatformRef()) // profiles-hook
	if availabilityReleases := a.buildReleases(a.AnilistPlatformRef); availabilityReleases != nil && a.newEpisodeAvailability != nil {
		a.startEpisodeAvailability(availabilityReleases.NewAutoSelect(releases.AutoSelectOptions{Logger: a.Logger}))
	}

	// The manga reader and its downloader are parked (internal/parked/manga).

	// +---------------------+
	// |      Playback       |
	// +---------------------+

	// The playback module (refactor step S-15), built by internal/host: the video core, the
	// native player, the media core (the desktop app's mpv core is parked, S-16c: direct streams
	// always open in the video core), the direct stream manager and the debrid stream start.
	if a.newPlayback != nil {
		a.playbackParts = a.newPlayback(PlaybackDeps{
			Logger:               a.Logger,
			WSEventManager:       a.WSEventManager,
			PlayerWSEventManager: a.playbackWS(), // profiles-hook
			Database:             a.Database,
			TorrentRepository:    a.TorrentRepository,
			ContinuityManager:    a.ContinuityManager,
			MetadataProviderRef:  a.MetadataProviderRef,
			PlatformRef:          a.playbackPlatformRef(), // profiles-hook
			IsOfflineRef:         a.IsOfflineRef(),
			RefreshAnimeCollection: func() {
				_, _ = a.RefreshAnimeCollection()
			},
			HMACTokenFunc: func(endpoint string, symbol string) string {
				qp, err := a.GetServerPasswordHMACAuth().GenerateQueryParam(endpoint, symbol)
				if err != nil {
					return ""
				}
				return qp
			},
			Providers:          a.debridProviders(),
			FileCacher:         a.FileCacher,
			TrackProbeCacheDir: filepath.Join(a.Config.Data.AppDataDir, "track-probe"), // Garceslab Anime
			DataDir:            a.Config.Data.AppDataDir,                               // Garceslab Anime (#100)
			Releases:           a.playbackReleases,                                     // the releases module (S-14)
			Viewers:            a.ViewerSessions,
			Lane:               a.playbackLane,
			HookManager:        a.HookManager,
			Bus:                a.eventBus, // Garceslab Anime
		})
		a.VideoCore = a.playbackParts.VideoCore
		a.MediacoreCoordinator = a.playbackParts.Coordinator
		a.DirectStreamManager = a.playbackParts.DirectStreams
		a.DebridClientRepository = a.playbackParts.DebridClient
		a.AddCleanupFunction(func() {
			_ = a.playbackParts.Close()
		})
	}

	// +---------------------+
	// |    Media Stream     |
	// +---------------------+

	// The playback module's transcoder (refactor step S-15 (d)), built with the module.
	if a.playbackParts != nil && a.playbackParts.Transcoder != nil {
		a.MediastreamRepository = a.playbackParts.Transcoder
		a.AddCleanupFunction(func() {
			a.MediastreamRepository.OnCleanup()
		})
	}

	// +---------------------+
	// |   Torrent Stream    |
	// +---------------------+

	a.TorrentstreamRepository = torrentstream.NewRepository(&torrentstream.NewRepositoryOptions{
		Logger:               a.Logger,
		BaseAnimeCache:       anilistapi.NewBaseAnimeCache(),
		CompleteAnimeCache:   anilistapi.NewCompleteAnimeCache(),
		MetadataProviderRef:  a.MetadataProviderRef,
		TorrentRepository:    a.TorrentRepository,
		PlatformRef:          a.playbackPlatformRef(), // profiles-hook
		WSEventManager:       a.WSEventManager,
		Database:             a.Database,
		DirectStreamManager:  a.DirectStreamManager,
		MediacoreCoordinator: a.MediacoreCoordinator,
		Releases:             a.playbackReleases, // the releases module (S-14)
		HookManager:          a.HookManager,
	})

	a.setPluginModules(PluginModules{
		VideoCore:            a.VideoCore,
		MediacoreCoordinator: a.MediacoreCoordinator,
		DirectStreamManager:  a.DirectStreamManager,
	})

	// The automatic library rescan (auto scanner) is parked with the local library scanner
	// (internal/parked/scanner, S-16b).

	// Nakama (watch together) is parked (internal/parked/nakama, S-16c).

	// +---------------------+
	// |      Playlist       |
	// +---------------------+

	// The playback module's playlist manager (refactor step S-15 (d)): it plays a playlist's
	// episodes one after the other, with the module's players and debrid client, the playback
	// platform (profiles-hook) and the torrent streams built above.
	if a.playbackParts != nil && a.playbackParts.StartPlaylists != nil {
		a.playbackParts.StartPlaylists(PlaylistDeps{
			TorrentstreamRepository: a.TorrentstreamRepository,
			Playlists:               a.Playlists,
		})
	}

	// +---------------------+
	// |   Anime Library     |
	// +---------------------+
	// What is left of the library explorer: renaming local files (super update). The explorer
	// itself is parked (internal/parked/libraryexplorer).
	a.LibraryExplorer = library_explorer.NewLibraryExplorer(library_explorer.NewLibraryExplorerOptions{
		Logger:   a.Logger,
		Database: a.Database,
	})

	a.InstallProfilesRuntime() // profiles-hook: lane, per-profile watch history, native auto-watching

}

// HandleNewDatabaseEntries initializes essential database collections.
// It creates an empty local files collection if one does not already exist.
func HandleNewDatabaseEntries(database *db.Database, logger *zerolog.Logger) {

	// Create initial empty local files collection if none exists
	if _, _, err := db_bridge.GetLocalFiles(database); err != nil {
		_, err := db_bridge.InsertLocalFiles(database, make([]*localfile.LocalFile, 0))
		if err != nil {
			logger.Fatal().Err(err).Msgf("app: Failed to initialize local files in the database")
		}
	}

}

// InitOrRefreshModules will initialize or refresh modules that depend on settings.
// This function is called:
//   - After the App instance is created
//   - After settings are updated.
//
// DEVNOTE: Make sure there's no blocking code in this function.
func (a *App) InitOrRefreshModules() {
	a.moduleMu.Lock()
	defer a.moduleMu.Unlock()

	a.Logger.Debug().Msgf("app: Refreshing modules")

	// Get settings from database
	settings, err := a.Database.GetSettings()
	if err != nil || settings == nil {
		a.Logger.Warn().Msg("app: Did not initialize modules, no settings found")
		return
	}

	a.settings.Store(settings) // Store settings instance in app
	if settings.Library != nil {
		a.libraryDir.Store(new(settings.GetLibrary().LibraryPath))

		if a.MetadataProviderRef.IsPresent() {
			a.MetadataProviderRef.Get().SetUseFallbackProvider(settings.GetLibrary().UseFallbackMetadataProvider)
		}
	}

	if settings.Anilist != nil {
		a.AnilistHealth.ShouldCache.Store(!settings.Anilist.DisableCacheLayer)
	}

	// +---------------------+
	// |   Module settings   |
	// +---------------------+
	// Refresh settings of modules that were initialized in initModulesOnce

	notifier.GlobalNotifier.SetSettings(a.Config.Data.AppDataDir, settings.GetNotifications(), a.Logger)

	// Refresh updater settings
	if settings.Library != nil {
		a.setPluginModules(PluginModules{
			AnimeLibraryPaths: a.Database.AllLibraryPathsFromSettings(settings),
		})

		if a.Updater != nil {
			a.Updater.SetEnabled(!settings.Library.DisableUpdateCheck)
			if settings.Library.UpdateChannel != "" {
				a.Updater.SetUpdateChannel(settings.Library.UpdateChannel)
			} else {
				a.Updater.SetUpdateChannel("github")
			}
		}

		// Update the torrent manager settings (thread safe)
		go a.TorrentRepository.SetSettings(&torrent.RepositorySettings{
			DefaultAnimeProvider: settings.Library.TorrentProvider,
			AutoSelectProvider:   settings.Library.AutoSelectTorrentProvider,
		})

	}

	if settings.MediaPlayer != nil {
		// The desktop media players are parked (internal/parked/mediaplayers): their settings
		// still load and save, and nothing reads the player parts.
		a.DirectStreamManager.SetSettings(&player.DirectStreamSettings{
			AutoPlayNextEpisode: settings.GetLibrary().AutoPlayNextEpisode,
			AutoUpdateProgress:  settings.GetLibrary().AutoUpdateProgress,
		})

		// Direct streams always open in the video core (directstream.GetPlaybackTarget): the
		// "MpvPrism" setting no longer sends them to the mpv core (desktop players are parked).
	} else {
		a.Logger.Warn().Msg("app: Did not initialize media player module, no settings found")
	}

	if a.VideoCore != nil {
		a.VideoCore.SetSettings(settings)
	}
	if a.MediacoreCoordinator != nil {
		a.MediacoreCoordinator.SetSettings(settings)
	}

	// Garceslab Anime: the torrent clients (qBittorrent, Transmission, the built-in client) and the
	// auto-downloader are parked (internal/parked/torrentclients, internal/parked/autodownloader).
	// Their settings (settings.Torrent, settings.AutoDownloader) still load and save, and do nothing.

	// +---------------------+
	// |   Library Watcher   |
	// +---------------------+

	// The library watcher (it told the auto scanner about new files) is parked with the local
	// library scanner (S-16b); the library size it computed is still updated.
	if settings.Library != nil && len(settings.Library.LibraryPath) > 0 {
		go a.UpdateLibrarySize(false)
	}

	// +---------------------+
	// |     Continuity      |
	// +---------------------+

	if settings.Library != nil && a.ContinuityManager != nil {
		go a.ContinuityManager.SetSettings(&continuity.Settings{
			WatchContinuityEnabled: settings.Library.EnableWatchContinuity,
		})
	}

	// Nakama is parked (S-16c): its settings (settings.Nakama) still load and save, and do nothing.

	a.Logger.Info().Msg("app: Refreshed modules")

}

// InitOrRefreshMediastreamSettings will initialize or refresh the mediastream settings.
// It is called after the App instance is created and after settings are updated.
func (a *App) InitOrRefreshMediastreamSettings() {

	var settings *models.MediastreamSettings
	var found bool
	settings, found = a.Database.GetMediastreamSettings()
	if !found {

		var err error
		settings, err = a.Database.UpsertMediastreamSettings(&models.MediastreamSettings{
			BaseModel: models.BaseModel{
				ID: 1,
			},
			TranscodeEnabled:    false,
			TranscodeHwAccel:    "cpu",
			TranscodePreset:     "fast",
			PreTranscodeEnabled: false,
		})
		if err != nil {
			a.Logger.Error().Err(err).Msg("app: Failed to initialize mediastream module")
			return
		}
	}

	// Fill in the default ffmpeg and ffprobe paths on a copy: settings can be the cached value, which
	// every reader shares, so changing it in place was a data race (#205). The cache gets the copy,
	// so readers still see the filled-in paths, as before.
	withDefaults := settings.WithDefaultExecutablePaths()
	a.Database.ReplaceCachedMediastreamSettings(settings, withDefaults)
	settings = withDefaults

	// Without the playback module (tests only) there is no transcoder to restart.
	if a.MediastreamRepository != nil {
		a.MediastreamRepository.InitializeModules(settings, a.Config.Cache.Dir, a.Config.Cache.TranscodeDir)
	}

	// Cleanup cache
	go func() {
		if settings.TranscodeEnabled {
			// If transcoding is enabled, trim files
			_ = a.FileCacher.TrimMediastreamVideoFiles()
		} else {
			// If transcoding is disabled, clear all files
			_ = a.FileCacher.ClearMediastreamVideoFiles()
		}
	}()

	a.secondarySettings.mediastream.Store(settings)
}

// InitOrRefreshTorrentstreamSettings will initialize or refresh the mediastream settings.
// It is called after the App instance is created and after settings are updated.
func (a *App) InitOrRefreshTorrentstreamSettings() {

	var settings *models.TorrentstreamSettings
	var found bool
	settings, found = a.Database.GetTorrentstreamSettings()
	if !found {

		var err error
		settings, err = a.Database.UpsertTorrentstreamSettings(&models.TorrentstreamSettings{
			BaseModel: models.BaseModel{
				ID: 1,
			},
			Enabled:                   false,
			AutoSelect:                true,
			PreferredResolution:       "",
			DisableIPV6:               false,
			DownloadDir:               "",
			AddToLibrary:              false,
			TorrentClientHost:         "",
			TorrentClientPort:         43213,
			StreamingServerHost:       "0.0.0.0",
			StreamingServerPort:       43214,
			IncludeInLibrary:          false,
			StreamUrlAddress:          "",
			SlowSeeding:               false,
			PreloadNextStream:         false,
			DisableAcceleratedStartup: false,
		})
		if err != nil {
			a.Logger.Error().Err(err).Msg("app: Failed to initialize mediastream module")
			return
		}
	}

	err := a.TorrentstreamRepository.InitModules(settings, a.Config.Server.Host, a.Config.Server.Port)
	if err != nil && settings.Enabled {
		a.Logger.Error().Err(err).Msg("app: Failed to initialize Torrent streaming module")
		//_, _ = a.Database.UpsertTorrentstreamSettings(&models.TorrentstreamSettings{
		//	BaseModel: models.BaseModel{
		//		ID: 1,
		//	},
		//	Enabled: false,
		//})
	}

	// Once: this runs on every torrent streaming settings save, and the list grew with each (#331).
	a.torrentstreamCleanupOnce.Do(func() {
		a.AddCleanupFunction(func() {
			a.TorrentstreamRepository.Shutdown()
		})
	})

	// Set torrent streaming settings in secondary settings
	// so the client can use them
	a.secondarySettings.torrentstream.Store(settings)
}

func (a *App) InitOrRefreshDebridSettings() {

	settings, found := a.Database.GetDebridSettings()
	if !found {

		var err error
		settings, err = a.Database.UpsertDebridSettings(&models.DebridSettings{
			BaseModel: models.BaseModel{
				ID: 1,
			},
			Enabled:                      false,
			Provider:                     "",
			ApiKey:                       "",
			IncludeDebridStreamInLibrary: false,
			StreamAutoSelect:             false,
			StreamPreferredResolution:    "",
		})
		if err != nil {
			a.Logger.Error().Err(err).Msg("app: Failed to initialize debrid module")
			return
		}
	}

	a.secondarySettings.debrid.Store(settings)

	if a.playbackParts == nil {
		return // no debrid client (tests without ConfigOptions.NewPlayback)
	}
	err := a.playbackParts.InitializeDebridProvider(settings)
	if err != nil {
		a.Logger.Error().Err(logging.RedactError(err)).Msg("app: Failed to initialize debrid provider") // #272
		return
	}
}

func (a *App) InitOrRefreshDummyDebridSettings() {
	settings, found := a.Database.GetDummyDebridSettings()
	if !found {
		var err error
		settings, err = a.Database.UpsertDummyDebridSettings(&models.DummyDebridSettings{
			BaseModel: models.BaseModel{
				ID: 1,
			},
			Enabled:                 false,
			ProfileName:             "Dummy Profile",
			FallbackFilePath:        "",
			Files:                   models.DummyDebridFiles{},
			Cached:                  true,
			ReadyDelayMs:            1500,
			ProgressIntervalMs:      250,
			FirstByteDelayMs:        350,
			BandwidthBytesPerSecond: 8 * 1024 * 1024,
			ChunkSize:               64 * 1024,
			JitterMs:                30,
		})
		if err != nil {
			a.Logger.Error().Err(err).Msg("app: Failed to initialize dummy debrid settings")
			return
		}
	}

	a.secondarySettings.dummyDebrid.Store(settings)
}

// InitOrRefreshAnilistData will initialize the Anilist anime collection and the account.
// This function should be called after App.Database is initialized and after settings are updated.
func (a *App) InitOrRefreshAnilistData() {
	a.Logger.Debug().Msg("app: Fetching Anilist data")

	var currUser *user.User
	acc, err := a.Database.GetAccount()
	if a.ProfilesRuntime != nil { // profiles-hook: the server's AniList account isn't a user anymore
		acc, err = nil, errors.New("local profiles")
	}
	if err != nil || acc == nil || acc.Username == "" {
		a.serverReady.Store(true)
		currUser = user.NewSimulatedUser() // Create a simulated user if no account is found
	} else {
		currUser, err = user.NewUser(acc)
		if err != nil {
			a.Logger.Error().Err(err).Msg("app: Failed to create user from account")
			return
		}
	}

	a.user.Store(currUser)

	// Set username to Anilist platform
	a.AnilistPlatformRef.Get().SetUsername(currUser.Viewer.Name)

	logAnilistAccount(a.Logger, currUser)

	go func() {
		// Its own err: this goroutine outlives the call and must not share the caller's.
		if _, err := a.RefreshAnimeCollection(); err != nil {
			a.Logger.Error().Err(err).Msg("app: Failed to fetch Anilist anime collection")
		}

		a.serverReady.Store(true)
		a.WSEventManager.SendEvent(events.ServerReady, nil)

		if _, err := a.RefreshMangaCollection(); err != nil {
			a.Logger.Error().Err(err).Msg("app: Failed to fetch Anilist manga collection")
		}
	}()

	a.Logger.Info().Msg("app: Fetched Anilist data")
}

func (a *App) performActionsOnce() {

	go func() {
		settings := a.Settings()
		if settings == nil || settings.Library == nil {
			return
		}

		if settings.GetLibrary().OpenWebURLOnStart {
			// Open the web URL
			err := browser.OpenURL(a.Config.GetServerURI("127.0.0.1"))
			if err != nil {
				a.Logger.Warn().Err(err).Msg("app: Failed to open web URL, please open it manually in your browser")
			} else {
				a.Logger.Info().Msg("app: Opened web URL")
			}
		}

		// "Refresh library on start" scanned the library: the scanner is parked (S-16b).

	}()

}

// PlaybackParts returns the playback module's parts (nil without ConfigOptions.NewPlayback).
func (a *App) PlaybackParts() *PlaybackParts { return a.playbackParts }

// EventBus returns the server's event bus between modules, created by NewApp (the extension bank
// sends its notices through it); internal/host gives it to the modules and closes it on shutdown.
func (a *App) EventBus() *eventbus.Bus { return a.eventBus }

// ExtensionsParts returns the extensions module's parts (ConfigOptions.NewExtensions).
func (a *App) ExtensionsParts() *ExtensionsParts { return a.extensionsParts }

// setPluginModules gives the plugin API the app's modules (ExtensionsParts.SetPluginModules).
// Nothing without the extensions module (an App built by hand in tests).
func (a *App) setPluginModules(modules PluginModules) {
	if a.extensionsParts == nil || a.extensionsParts.SetPluginModules == nil {
		return
	}
	a.extensionsParts.SetPluginModules(modules)
}

// debridSettings returns how plugins read the debrid client's settings (nil without the playback
// module).
func (a *App) debridSettings() func() *models.DebridSettings {
	if a.playbackParts == nil {
		return nil
	}
	return a.playbackParts.DebridSettings
}

// debridProviders builds the debrid client's provider factory from ConfigOptions.DebridProviders
// (the debrid module, refactor step S-13), or nil when internal/host didn't pass one (mobile/).
func (a *App) debridProviders() debrid.ProviderFactory {
	if a.newDebridProviders == nil {
		return nil
	}
	return a.newDebridProviders(a.Logger, a.Database, a.FeatureFlags.DummyDebrid)
}

// logAnilistAccount says whether the server runs with a real AniList account. Seanime logged
// "Authenticated to AniList" in both cases, also for the simulated user that has no token (#179).
func logAnilistAccount(logger *zerolog.Logger, u *user.User) {
	if u == nil || u.IsSimulated {
		logger.Info().Msg("app: No AniList account, running with a simulated user")
		return
	}
	logger.Info().Msg("app: Authenticated to AniList")
}
