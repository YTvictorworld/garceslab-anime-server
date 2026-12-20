package directstream

import (
	"context"
	"net/http"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/events"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/modules/extensions/contracts/hook"
	continuity "seanime/internal/modules/library/contracts/continuity"
	mkvparser "seanime/internal/modules/playback/infrastructure/matroska"
	"seanime/internal/modules/playback/infrastructure/mediacore"
	"seanime/internal/modules/playback/infrastructure/nativeplayer"
	"seanime/internal/modules/playback/infrastructure/videocore"
	"seanime/internal/player"
	"seanime/internal/util"
	"seanime/internal/util/result"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
)

// Manager handles direct stream playback and progress tracking for the built-in video player.
// It is similar to playbackmanager.PlaybackManager.
type (
	Manager struct {
		Logger *zerolog.Logger

		// ------------ Modules ------------- //

		wsEventManager             events.WSEventManagerInterface
		continuityManager          continuity.Manager
		metadataProviderRef        *util.Ref[metadata_provider.Provider]
		platformRef                *util.Ref[platform.Platform]
		refreshAnimeCollectionFunc func()                                      // This function is called to refresh the AniList collection
		hmacTokenFunc              func(endpoint string, symbol string) string // Generates HMAC token query param for stream URLs
		// hookManager is the server's hook manager (S-18b (d)): the episode collections it builds
		// trigger their hooks on it.
		hookManager hook.Manager

		nativePlayer         *nativeplayer.NativePlayer
		videoCore            *videocore.VideoCore
		mediacoreCoordinator *mediacore.Coordinator
		mediacoreSubscriber  player.Subscriber

		// --------- Playback Context -------- //

		playbackMu            sync.Mutex
		playbackCtx           context.Context
		playbackCtxCancelFunc context.CancelFunc

		// ---------- Playback State ---------- //

		currentStream          mo.Option[Stream] // The current stream being played
		currentPlaybackId      string
		currentPlaybackClient  string
		replacedPlaybackId     string
		replacedPlaybackClient string
		preparingClientID      string
		preparingTarget        PlaybackTarget
		preparationCanceled    bool
		preparationCancelFunc  func()
		currentPlaybackTarget  PlaybackTarget

		// \/ Stream playback
		// This is set by [SetStreamEpisodeCollection]
		currentStreamEpisodeCollection mo.Option[*anime.EpisodeCollection]

		settings *Settings

		isOfflineRef    *util.Ref[bool]
		animeCollection mo.Option[*anilist.AnimeCollection]
		animeCache      *result.Cache[int, *anilist.BaseAnime]

		parserCache *result.Cache[string, *mkvparser.MetadataParser]

		// proxyClient proxies the streams' bytes from the CDN (videoProxyClient).
		proxyClient     *http.Client
		proxyClientOnce sync.Once

		// loadStreamLockedHook runs while loadStream holds playbackMu (a seam for tests; nil in
		// production).
		loadStreamLockedHook func()
		//playbackStatusSubscribers *result.Map[string, *PlaybackStatusSubscriber]
	}

	NewManagerOptions struct {
		Logger                     *zerolog.Logger
		WSEventManager             events.WSEventManagerInterface
		MetadataProviderRef        *util.Ref[metadata_provider.Provider]
		ContinuityManager          continuity.Manager
		PlatformRef                *util.Ref[platform.Platform]
		RefreshAnimeCollectionFunc func()
		IsOfflineRef               *util.Ref[bool]
		NativePlayer               *nativeplayer.NativePlayer
		VideoCore                  *videocore.VideoCore
		MediacoreCoordinator       *mediacore.Coordinator
		HMACTokenFunc              func(endpoint string, symbol string) string
		// HookManager is the server's hook manager (S-18b (d); nil: no plugin hears them, tests only).
		HookManager hook.Manager
	}
)

func NewManager(options NewManagerOptions) *Manager {
	ret := &Manager{
		Logger:                     options.Logger,
		wsEventManager:             options.WSEventManager,
		metadataProviderRef:        options.MetadataProviderRef,
		continuityManager:          options.ContinuityManager,
		platformRef:                options.PlatformRef,
		refreshAnimeCollectionFunc: options.RefreshAnimeCollectionFunc,
		hmacTokenFunc:              options.HMACTokenFunc,
		isOfflineRef:               options.IsOfflineRef,
		currentStream:              mo.None[Stream](),
		nativePlayer:               options.NativePlayer,
		videoCore:                  options.VideoCore,
		mediacoreCoordinator:       options.MediacoreCoordinator,
		parserCache:                result.NewCache[string, *mkvparser.MetadataParser](),
		hookManager:                options.HookManager,
	}
	if ret.mediacoreCoordinator != nil {
		ret.mediacoreSubscriber = ret.mediacoreCoordinator.Subscribe("directstream")
	}
	ret.listenToPlayerEvents()

	return ret
}

type PlaybackTarget string

const (
	// PlaybackTargetVideoCore is the web player (and the TV's): every direct stream opens in it.
	PlaybackTargetVideoCore PlaybackTarget = "videocore"
)

// GetPlaybackTarget is the player a direct stream opens in: always the video core. It used to be
// the mpv core when "MpvPrism" was on in the media player settings (Garceslab Anime parked the
// desktop media players). It must not lock playbackMu: loadStream calls it with playbackMu held.
func (m *Manager) GetPlaybackTarget() PlaybackTarget {
	return PlaybackTargetVideoCore
}

func (m *Manager) SetAnimeCollection(ac *anilist.AnimeCollection) {
	m.animeCollection = mo.Some(ac)
}

func (m *Manager) SetSettings(s *Settings) {
	m.settings = s
}

// GetHMACTokenQueryParam returns an HMAC token query param for the given endpoint, or empty string if not available.
func (m *Manager) GetHMACTokenQueryParam(endpoint string, symbol string) string {
	if m.hmacTokenFunc != nil {
		return m.hmacTokenFunc(endpoint, symbol)
	}
	return ""
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (m *Manager) getAnime(ctx context.Context, mediaId int) (*anilist.BaseAnime, error) {
	media, ok := m.animeCache.Get(mediaId)
	if ok {
		return media, nil
	}

	// Find in anime collection
	animeCollection, ok := m.animeCollection.Get()
	if ok {
		media, ok := animeCollection.FindAnime(mediaId)
		if ok {
			return media, nil
		}
	}

	// Find in platform
	media, err := m.platformRef.Get().GetAnime(ctx, mediaId)
	if err != nil {
		return nil, err
	}

	// Cache
	m.animeCache.SetT(mediaId, media, 1*time.Hour)

	return media, nil
}
