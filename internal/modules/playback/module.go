// Package playback is the playback module: starting and cancelling the debrid streams (one slot
// for the relayed stream and one per client for direct streams) and the players that play them
// (the video core, the native player, the media core and the direct stream manager, with the
// Matroska parser), refactor step S-15 (see README.md).
//
// This file wires the module (only internal/host imports it): New builds the players and the
// debrid stream start from what host passes in Deps. Other code uses the module only through
// contracts/ and the player port (internal/player).
package playback

import (
	"context"
	"net/http"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/events"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/extensions/contracts/hook"
	library "seanime/internal/modules/library/contracts"
	continuity "seanime/internal/modules/library/contracts/continuity"
	"seanime/internal/modules/playback/application/debridstream"
	"seanime/internal/modules/playback/application/manualtracking"
	"seanime/internal/modules/playback/application/ocrtracks"
	"seanime/internal/modules/playback/application/playbacksession"
	"seanime/internal/modules/playback/application/playlist"
	"seanime/internal/modules/playback/application/preparenext"
	"seanime/internal/modules/playback/application/viewersessions"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/modules/playback/infrastructure/budget"
	"seanime/internal/modules/playback/infrastructure/directstream"
	"seanime/internal/modules/playback/infrastructure/mediacore"
	"seanime/internal/modules/playback/infrastructure/nativeplayer"
	mediastream "seanime/internal/modules/playback/infrastructure/transcoder"
	"seanime/internal/modules/playback/infrastructure/videocore"
	"seanime/internal/modules/playback/webapi"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"
	releases "seanime/internal/modules/releases/contracts"
	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/player"
	"seanime/internal/releases/localfile"
	"seanime/internal/shared/eventbus"
	"seanime/internal/shared/thermal"
	"seanime/internal/torrents/torrent"
	"seanime/internal/torrentstream"
	"seanime/internal/util"
	"seanime/internal/util/filecache"
	"sync/atomic"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// Deps is what the module needs. core.NewApp builds most of them (the torrent search, the
// metadata provider, the AniList platform and the watch history are still legacy or other
// modules'), so internal/host passes New to core as a constructor (core.ConfigOptions.NewPlayback).
type Deps struct {
	Logger *zerolog.Logger
	// WSEventManager sends the debrid client's events; PlayerWSEventManager the players' (only
	// the devices of the profile that owns the playback hear their "broadcasts", profiles-hook).
	WSEventManager       events.WSEventManagerInterface
	PlayerWSEventManager events.WSEventManagerInterface
	Database             *db.Database
	TorrentRepository    *torrent.Repository
	ContinuityManager    continuity.Manager
	MetadataProviderRef  *util.Ref[metadata_provider.Provider]
	// PlatformRef is the playback platform (the playing profile's lists, profiles-hook).
	PlatformRef  *util.Ref[platform.Platform]
	IsOfflineRef *util.Ref[bool]
	// RefreshAnimeCollection refreshes the app's anime collection after a progress update.
	RefreshAnimeCollection func()
	// HMACTokenFunc signs the direct stream URLs with the server password ("" without one).
	HMACTokenFunc func(endpoint string, symbol string) string
	// Providers builds the debrid provider the settings name (the debrid module).
	Providers debrid.ProviderFactory
	// FileCacher keeps the transcoder's media information.
	FileCacher *filecache.Cacher
	// TrackProbeCacheDir keeps the MKV track lists read by the subtitle-aware auto-select.
	TrackProbeCacheDir string
	// DataDir is the app data folder: the transcoder's folder before its settings are loaded.
	DataDir string
	// Releases are the releases module's services (nil: streams can't choose a release).
	Releases releases.Releases
	// Viewers returns the viewer sessions registry and Lane the relayed playback lane (both nil
	// without profiles). They are read on every call: core installs the profiles runtime after it
	// builds the module.
	Viewers func() sessions.Registry
	Lane    func() profiles.PlaybackLane
	// HookManager is the server's hook manager (the extensions module's, refactor step S-18b
	// (d)): the module's plugin hooks run on it.
	HookManager hook.Manager
	// Bus is the server's event bus (Garceslab Anime, subtitle translation and #76): the stream
	// starts publish on it and "prepare the next episode" listens to the episode progress (nil:
	// neither).
	Bus *eventbus.Bus
	// Getenv reads SEANIME_PREPARE_NEXT_EPISODE (nil: os.Getenv).
	Getenv func(string) string
}

// Module is the playback module. Its routes are the per-device manual tracking, the debrid stream
// start and cancel and the direct stream routes (the transcoder's, video core, playlist and torrent
// streaming routes are its Web, refactor step S-19 (b)); it has no
// background work of its own: the players work on request (the viewer sessions' checks are the
// profiles module's registry's).
type Module struct {
	videoCore     *videocore.VideoCore
	coordinator   *mediacore.Coordinator
	directStreams *directstream.Manager
	transcoder    *mediastream.Repository
	debridClient  *debridstream.Repository
	sessions      *viewersessions.Service
	handler       *webapi.Handler
	// playlists plays a playlist's episodes one after the other (nil until StartPlaylists).
	playlists *playlist.Manager
	// deps are kept for what is built after New (the playlist manager).
	deps Deps
	// shutdownTimeout bounds how long Close waits for the media core's work to end (#279).
	shutdownTimeout time.Duration
	// prepareNext is "prepare the next episode" (#76, prepare_next.go); progressSub its
	// subscription to the episode progress (Start/Stop).
	prepareNext    *preparenext.Service
	prepareEnabled atomic.Pointer[func(ctx context.Context, profileID int64) bool]
	progressSub    *eventbus.Subscription[library.EpisodeProgressEvent]
	progressDone   chan struct{}
	// nativePlayer sends the players' events (the playback sessions' subtitles).
	nativePlayer *nativeplayer.NativePlayer
	// playback are the browsers' playback sessions (#100; nil if they couldn't be set up).
	playback *playbackSessions
	// ocr recognises image subtitle tracks (#100 §5; nil without seanime.db).
	ocr *playbackOCR
	// clientID reads the client id a playback session link's request named (SetPorts).
	clientID func(c echo.Context) string
}

// defaultShutdownTimeout: what Close waits for normally ends in milliseconds (a watch history
// save and trim, a progress update whose request is cancelled, a callback stopping a transcode).
// Ten seconds leaves room for a slow disk or a transcoder that takes a while to stop, and still
// bounds the server's shutdown and the restart for an update if a callback is stuck.
const defaultShutdownTimeout = 10 * time.Second

// Ports are what the module's routes need from legacy code (core.App and the request
// middleware). core.NewApp builds the module before core.App is complete, so internal/host sets
// them afterwards (SetPorts), as it does for the profiles module.
type Ports struct {
	// Viewers returns the viewer sessions registry (nil without profiles).
	Viewers func() sessions.Registry
	// AnimeCollection returns the requesting profile's anime collection.
	AnimeCollection func(ctx context.Context) (*anilist.AnimeCollection, error)
	// Platform returns the active AniList platform.
	Platform func() platform.Platform
	// RefreshCollection refreshes the requesting profile's anime collection.
	RefreshCollection func(ctx context.Context)
	// OnPlaying runs when a device starts playing an episode it tracks.
	OnPlaying func(ctx context.Context, mediaID, episode int)
	// ClientID and ClientPlatform read what the client identity middleware resolved.
	ClientID       func(c echo.Context) string
	ClientPlatform func(c echo.Context) string
	// PresentedClientID is the client id the request named itself ("" when it named none: a
	// native video player sends no header or cookie). The playback session links use it; nil:
	// ClientID.
	PresentedClientID func(c echo.Context) string
	// The legacy access checks of the direct stream routes (S-15 (d)): may the request consume
	// media (MediaConsumptionGuard answers 403, MediaConsumptionDenied only returns the error),
	// and may it use this filesystem path in strict mode.
	MediaConsumptionGuard     func(c echo.Context) error
	MediaConsumptionDenied    func(r *http.Request) error
	StrictFilesystemPathGuard func(c echo.Context, path string) error
	// LocalFiles returns the library's local files.
	LocalFiles func() ([]*localfile.LocalFile, error)
	// SubtitleStatus returns a file's automatic subtitle translation state for the external
	// player link (the subtitle translation module's Service.StreamStatus; nil: left out).
	SubtitleStatus func(ctx context.Context, req subtranslate.FileRequest) subtranslate.JobStatus
	// PrepareNextEnabled reports whether a profile prepares the next episode (its player
	// preference; nil: on).
	PrepareNextEnabled func(ctx context.Context, profileID int64) bool
	// Network is the request's network, "lan", "tailnet" or "internet" (the security module's
	// classifier; #100: a browser's default quality).
	Network func(c echo.Context) string
	// Thermometer is the server's shared temperature reader (internal/shared/thermal; #100: no
	// new video conversion when the machine runs hot; nil: no heat check).
	Thermometer *thermal.Shared
}

// SetPorts sets the ports of the module's routes; call it before Routes.
func (m *Module) SetPorts(ports Ports) {
	if ports.SubtitleStatus != nil {
		m.debridClient.SetSubtitleStatus(ports.SubtitleStatus)
	} else {
		m.debridClient.SetSubtitleStatus(nil)
	}
	if ports.PrepareNextEnabled != nil {
		m.prepareEnabled.Store(&ports.PrepareNextEnabled)
	}
	tracking := manualtracking.New(manualtracking.Ports{
		Viewers:           ports.Viewers,
		AnimeCollection:   ports.AnimeCollection,
		Platform:          ports.Platform,
		RefreshCollection: ports.RefreshCollection,
		OnPlaying:         ports.OnPlaying,
	})
	m.handler = webapi.NewHandler(tracking, m.sessions, webapi.Ports{
		ClientID:                  ports.ClientID,
		PresentedClientID:         ports.PresentedClientID,
		ClientPlatform:            ports.ClientPlatform,
		DirectStreams:             func() player.DirectStreams { return m.directStreams },
		VideoCore:                 func() player.VideoCore { return m.videoCore },
		MediaConsumptionGuard:     ports.MediaConsumptionGuard,
		MediaConsumptionDenied:    ports.MediaConsumptionDenied,
		StrictFilesystemPathGuard: ports.StrictFilesystemPathGuard,
		LocalFiles:                ports.LocalFiles,
		Network:                   ports.Network,
	})
	m.clientID = ports.ClientID
	if ports.PresentedClientID != nil {
		m.clientID = ports.PresentedClientID
	}
	if m.playback != nil {
		m.handler.SetPlaybackSessions(m.playback.svc)
		ps := m.playback
		m.handler.SetConversionStatus(func() webapi.ConversionStatus { return ps.conversionStatus(m) })
		if ports.Thermometer != nil {
			var th budget.Thermometer = ports.Thermometer
			ps.thermometer.Store(&th)
		}
	}
	if m.ocr != nil {
		if ports.Thermometer != nil {
			var th ocrtracks.Thermometer = ports.Thermometer
			m.ocr.thermometer.Store(&th)
		}
		m.handler.SetOCR(m.ocrRoutes())
	}
}

// Name is the module's folder name.
func (m *Module) Name() string { return "playback" }

// Web is the playback routes that moved from internal/handlers (refactor step S-19 (b)): the
// transcoder, the video core, the playlists and torrent streaming. internal/host builds them with
// NewWeb and mounts them on the normal server and on the mobile server, as it did before.
type (
	Web         = webapi.WebHandler
	WebDeps     = webapi.WebDeps
	WebApp      = webapi.WebApp
	WebSecurity = webapi.WebSecurity
)

// NewWeb builds the playback routes from the legacy app (an adapter over core.App), the security
// module's checks and the library and catalog routes the playlists use.
func NewWeb(deps WebDeps) *Web { return webapi.NewWebHandler(deps) }

// Routes adds the per-device manual tracking routes, the debrid stream routes and the direct
// stream routes (nothing before SetPorts).
func (m *Module) Routes(v1 *echo.Group) {
	if m.handler != nil {
		m.handler.Routes(v1)
	}
}

// Start listens to the episode progress for "prepare the next episode" (prepare_next.go); the
// players work on request.
func (m *Module) Start(context.Context) error {
	if m.playback != nil {
		m.playback.start() // the video converter's self-check and the conversion budget (#100)
	}
	if m.ocr != nil {
		m.ocr.svc.Start() // the OCR worker (#100 §5)
	}
	return m.startPrepareNext()
}

// Stop ends "prepare the next episode"; core stops the media core on shutdown (Close), as before.
func (m *Module) Stop(ctx context.Context) error {
	if m.playback != nil {
		m.playback.stop()
	}
	m.stopPrepareNext()
	// Garceslab Anime: the translation state still on its way to a browser's player.
	if m.debridClient != nil {
		m.debridClient.Close(ctx)
	}
	return nil
}

// New builds the module from its Deps, in the order core built the players before: the video
// core, the native player on it, the media core with the video core as its only backend (the
// desktop mpv core is parked), the direct stream manager and the debrid stream start.
func New(deps Deps) *Module {
	vc := videocore.New(videocore.NewVideoCoreOptions{
		WsEventManager:             deps.PlayerWSEventManager,
		Logger:                     deps.Logger,
		ContinuityManager:          deps.ContinuityManager,
		MetadataProviderRef:        deps.MetadataProviderRef,
		PlatformRef:                deps.PlatformRef,
		RefreshAnimeCollectionFunc: deps.RefreshAnimeCollection,
		IsOfflineRef:               deps.IsOfflineRef,
	})
	np := nativeplayer.New(nativeplayer.NewNativePlayerOptions{
		WsEventManager: deps.PlayerWSEventManager,
		Logger:         deps.Logger,
		VideoCore:      vc,
	})
	coordinator := mediacore.NewCoordinator(mediacore.NewCoordinatorOptions{
		Logger:                     deps.Logger,
		MetadataProviderRef:        deps.MetadataProviderRef,
		ContinuityManager:          deps.ContinuityManager,
		PlatformRef:                deps.PlatformRef,
		RefreshAnimeCollectionFunc: deps.RefreshAnimeCollection,
		IsOfflineRef:               deps.IsOfflineRef,
		Backends: map[player.Target]mediacore.Backend{
			player.TargetVideoCore: videocore.NewAdapter(vc, np),
		},
	})
	coordinator.SetupSharedEffects()
	directStreams := directstream.NewManager(directstream.NewManagerOptions{
		Logger:                     deps.Logger,
		WSEventManager:             deps.PlayerWSEventManager,
		ContinuityManager:          deps.ContinuityManager,
		MetadataProviderRef:        deps.MetadataProviderRef,
		PlatformRef:                deps.PlatformRef,
		RefreshAnimeCollectionFunc: deps.RefreshAnimeCollection,
		IsOfflineRef:               deps.IsOfflineRef,
		NativePlayer:               np,
		VideoCore:                  vc,
		MediacoreCoordinator:       coordinator,
		HMACTokenFunc:              deps.HMACTokenFunc,
		HookManager:                deps.HookManager,
	})
	debridClient := debridstream.NewRepository(&debridstream.NewRepositoryOptions{
		HookManager:         deps.HookManager,
		Logger:              deps.Logger,
		WSEventManager:      deps.WSEventManager,
		Database:            deps.Database,
		TorrentRepository:   deps.TorrentRepository,
		DirectStreamManager: directStreams,
		MetadataProviderRef: deps.MetadataProviderRef,
		PlatformRef:         deps.PlatformRef,
		Providers:           deps.Providers,
		TrackProbeCacheDir:  deps.TrackProbeCacheDir,
		Releases:            deps.Releases,
		Bus:                 deps.Bus,
	})
	// The browsers' playback sessions end with their viewer's session (set below, once built).
	var sessionsOf *playbackSessions
	m := &Module{
		nativePlayer:    np,
		deps:            deps,
		shutdownTimeout: defaultShutdownTimeout,
		videoCore:       vc,
		coordinator:     coordinator,
		directStreams:   directStreams,
		debridClient:    debridClient,
		// The transcoder (was internal/mediastream, refactor step S-15 (d)), on the media core's
		// events (it stops a client's transcode when its playback ends).
		transcoder: mediastream.NewRepository(&mediastream.NewRepositoryOptions{
			Logger:               deps.Logger,
			WSEventManager:       deps.WSEventManager,
			FileCacher:           deps.FileCacher,
			MediacoreCoordinator: coordinator,
			DataDir:              deps.DataDir,
		}),
		sessions: viewersessions.New(viewersessions.Ports{
			Viewers: deps.Viewers,
			Lane:    deps.Lane,
			Streams: func() playback.Streams { return debridClient },
			ResolveMagnet: func(t *hibiketorrent.AnimeTorrent) (string, error) {
				return deps.TorrentRepository.ResolveMagnetLink(t)
			},
			Logger: deps.Logger,
			// #100: a browser playing directly through the relay whose viewer session ended
			// (stopped in Settings, replaced by another device, gone): its player's session on
			// the media core is ended, so the relayed lane is free again.
			EndRelayed: func(clientID string, mediaID, episode int) {
				key, ok := coordinator.GetActiveSession()
				if !ok || key.ClientID != clientID {
					return
				}
				// Only that episode: the same device may have started another one meanwhile.
				if info, ok := coordinator.GetActivePlaybackInfo(); ok && info != nil {
					if mediaID != 0 && info.Media != nil && info.Media.GetID() != mediaID {
						return
					}
					if episode != 0 && info.Episode != nil && info.Episode.EpisodeNumber != episode {
						return
					}
				}
				coordinator.Terminate(key)
			},
			// Garceslab Anime: the subtitle translation stops counting the device as a viewer.
			OnStopped: func(clientID string, profileID int64) {
				if sessionsOf != nil {
					sessionsOf.svc.EndForClient(clientID)
				}
				if deps.Bus != nil {
					eventbus.Publish(deps.Bus, eventbus.NewTopic[playback.StreamStoppedEvent](playback.StreamStoppedTopic),
						playback.StreamStoppedEvent{ClientID: clientID, ProfileID: profileID})
				}
			},
		}),
	}
	m.prepareNext = newPrepareNext(m, deps)
	if o := newPlaybackOCR(deps); o != nil {
		m.ocr = o
		debridClient.SetOCRTrigger(o.trigger)
	}
	if ps, err := newPlaybackSessions(m, deps); err != nil {
		if deps.Logger != nil {
			deps.Logger.Error().Err(err).Msg("playback: Browsers' playback sessions are unavailable")
		}
	} else {
		m.playback, sessionsOf = ps, ps
		debridClient.SetBrowserSessions(browserSessions{svc: ps.svc})
	}
	return m
}

// StartPlaylists builds the playlist manager, which listens to the clients' playlist events on its
// own. core calls it once the torrent streams exist (they are still legacy and built after the
// module); playlists are the library module's playlist queries (nil: none, as on mobile/).
func (m *Module) StartPlaylists(torrentstreams *torrentstream.Repository, playlists anime.PlaylistStore) {
	m.playlists = playlist.NewManager(&playlist.NewManagerOptions{
		TorrentstreamRepository: torrentstreams,
		DebridClientRepository:  m.debridClient,
		DirectStreamManager:     m.directStreams,
		PlatformRef:             m.deps.PlatformRef, // profiles-hook
		WSEventManager:          m.deps.WSEventManager,
		MediacoreCoordinator:    m.coordinator,
		Playlists:               playlists,
		Logger:                  m.deps.Logger,
	})
}

// PlaylistsStarted reports whether StartPlaylists built the playlist manager (the host's wiring
// test checks it).
func (m *Module) PlaylistsStarted() bool { return m.playlists != nil }

// InstallViewerSessions connects the viewer sessions to the relayed playback lane and to the
// debrid streams (core calls it each time it installs the profiles runtime).
func (m *Module) InstallViewerSessions() { m.sessions.Install() }

// DebridClient is the debrid client: the debrid streams and the torrents on the account.
func (m *Module) DebridClient() playback.DebridClient { return m.debridClient }

// VideoCore is the web and TV player's server side.
func (m *Module) VideoCore() player.VideoCore { return m.videoCore }

// Coordinator is the media core: the active playback session.
func (m *Module) Coordinator() player.Coordinator { return m.coordinator }

// Transcoder is the transcoder: direct play and HLS transcoding of local files.
func (m *Module) Transcoder() player.Transcoder { return m.transcoder }

// DirectStreams is the direct stream manager.
func (m *Module) DirectStreams() player.DirectStreams { return m.directStreams }

// Close stops the viewer sessions' idle and disconnect checks, then stops the media core and
// waits, at most shutdownTimeout, for the work it started (core runs it on shutdown, and before
// restarting for an update).
func (m *Module) Close() error {
	if m.sessions != nil {
		m.sessions.Close()
	}
	if m.playback != nil {
		m.playback.close(m.coordinator)
	}
	if m.ocr != nil {
		m.ocr.svc.Close()
	}
	if m.transcoder != nil {
		m.transcoder.ClosePlaybackCassette()
	}
	ctx, cancel := context.WithTimeout(context.Background(), m.shutdownTimeout)
	defer cancel()
	return m.coordinator.Shutdown(ctx)
}

// InitializeDebridProvider sets the debrid provider from the debrid settings (called each time
// they change). The settings are a legacy model, so this is not part of the contract.
func (m *Module) InitializeDebridProvider(settings *models.DebridSettings) error {
	return m.debridClient.InitializeProvider(settings)
}

// DebridSettings returns the debrid settings the provider was set from.
func (m *Module) DebridSettings() *models.DebridSettings { return m.debridClient.GetSettings() }

// ocrRoutes is what the OCR routes use: the OCR service, the sessions' and the direct plays'
// files, and the on-demand request for a session's image track.
func (m *Module) ocrRoutes() *webapi.OCRPort {
	o := m.ocr
	p := &webapi.OCRPort{
		Tracks:      o.svc.Tracks,
		SRT:         o.svc.SRT,
		Allow:       o.svc.Allow,
		PlayingFile: m.debridClient.PlayingFile,
	}
	if m.playback != nil {
		svc := m.playback.svc
		p.SessionFile = svc.SessionFile
		p.Request = func(sessionID, clientID string, track int64) (domain.OCRState, error) {
			file, open, sub, err := svc.OCRSource(sessionID, clientID, track)
			if err != nil {
				return "", err
			}
			lang, ok := domain.OCRLanguage(sub.Language)
			if !ok {
				return "", &playbacksession.Error{Code: "OCR_LANGUAGE", Status: http.StatusBadRequest,
					Message: "Text can only be read from English, French or Spanish image subtitles.", Err: ocrtracks.ErrNotFound}
			}
			if !o.ready(lang) {
				return "", &playbacksession.Error{Code: "OCR_UNAVAILABLE", Status: http.StatusServiceUnavailable,
					Message: "This server can't read text from image subtitles right now.", Err: ocrtracks.ErrNotFound}
			}
			return o.enqueue(file, track, lang, open, sessionID)
		}
	}
	return p
}
