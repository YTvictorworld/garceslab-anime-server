package torrentstream

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/events"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/extensions/contracts/hook"
	releases "seanime/internal/modules/releases/contracts"
	"seanime/internal/player"

	"seanime/internal/modules/catalog/contracts/platform"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/torrents/torrent"
	"seanime/internal/util"
	"seanime/internal/util/result"
	"sync"
	"sync/atomic"

	itorrent "github.com/anacrolix/torrent"
	"github.com/rs/zerolog"
	"github.com/samber/mo"
)

type (
	Repository struct {
		client   *Client
		handler  *handler
		playback playback
		settings mo.Option[Settings] // None by default, set and refreshed by [SetSettings]

		selectionHistoryMap *result.Map[int, *hibiketorrent.AnimeTorrent] // Key: AniList media ID

		// releases are the releases module's services (refactor step S-14); autoSelect is built
		// with them. nil: no auto-select or file analysis (mobile/).
		releases   releases.Releases
		autoSelect releases.AutoSelect

		// Injected dependencies
		torrentRepository    *torrent.Repository
		baseAnimeCache       *anilistapi.BaseAnimeCache
		completeAnimeCache   *anilistapi.CompleteAnimeCache
		platformRef          *util.Ref[platform.Platform]
		wsEventManager       events.WSEventManagerInterface
		metadataProviderRef  *util.Ref[metadata_provider.Provider]
		directStreamManager  player.DirectStreams
		mediacoreCoordinator player.Coordinator
		logger               *zerolog.Logger
		db                   *db.Database

		onEpisodeCollectionChanged func(ec *anime.EpisodeCollection)

		previousStreamOptions mo.Option[*StartStreamOptions]
		preloadedStream       mo.Option[*preloadedStream]
		streamActionMu        sync.Mutex
		startRequestId        atomic.Uint64
		startCancelMu         sync.Mutex
		startCancel           context.CancelFunc
		startCancelId         uint64
		shouldPreloadStream   atomic.Bool // Flag on whether the client should prepare a stream
		// streamResolution reads the preferred resolution of the profile a start is for (#101,
		// SetStreamResolution); nil: the server's.
		streamResolution atomic.Pointer[func(ctx context.Context) (string, bool)]

		acceleratedStartup bool
		// hooks is the server's hook manager (S-18b (d); nil: no plugin hears them, tests only).
		hooks hook.Manager
	}

	Settings struct {
		models.TorrentstreamSettings
		Host string
		Port int
	}

	preloadedStream struct {
		Torrent    *itorrent.Torrent
		File       *itorrent.File
		Options    *StartStreamOptions
		CancelFunc context.CancelFunc
	}

	NewRepositoryOptions struct {
		Logger               *zerolog.Logger
		TorrentRepository    *torrent.Repository
		BaseAnimeCache       *anilistapi.BaseAnimeCache
		CompleteAnimeCache   *anilistapi.CompleteAnimeCache
		PlatformRef          *util.Ref[platform.Platform]
		MetadataProviderRef  *util.Ref[metadata_provider.Provider]
		WSEventManager       events.WSEventManagerInterface
		Database             *db.Database
		DirectStreamManager  player.DirectStreams
		MediacoreCoordinator player.Coordinator
		// Releases are the releases module's services, passed in by internal/host through core.
		Releases releases.Releases
		// HookManager is the server's hook manager (S-18b (d)).
		HookManager hook.Manager
	}
)

// SetStreamResolution sets the profiles-hook that returns the preferred resolution of the profile
// a start is for (#101); ok false: the server's value. nil removes it.
func (r *Repository) SetStreamResolution(f func(ctx context.Context) (string, bool)) {
	if f == nil {
		r.streamResolution.Store(nil)
		return
	}
	r.streamResolution.Store(&f)
}

// preferredResolution is the resolution a start for the profile in ctx looks for: the profile's
// own (#101), else the server's ("" = the highest).
func (r *Repository) preferredResolution(ctx context.Context) string {
	if f := r.streamResolution.Load(); f != nil {
		if v, ok := (*f)(ctx); ok {
			return v
		}
	}
	if s, ok := r.settings.Get(); ok {
		return s.PreferredResolution
	}
	return ""
}

// NewRepository creates a new injectable Repository instance
func NewRepository(opts *NewRepositoryOptions) *Repository {
	ret := &Repository{
		client:                nil,
		handler:               nil,
		settings:              mo.Option[Settings]{},
		selectionHistoryMap:   result.NewMap[int, *hibiketorrent.AnimeTorrent](),
		torrentRepository:     opts.TorrentRepository,
		baseAnimeCache:        opts.BaseAnimeCache,
		completeAnimeCache:    opts.CompleteAnimeCache,
		platformRef:           opts.PlatformRef,
		wsEventManager:        opts.WSEventManager,
		metadataProviderRef:   opts.MetadataProviderRef,
		logger:                opts.Logger,
		db:                    opts.Database,
		directStreamManager:   opts.DirectStreamManager,
		mediacoreCoordinator:  opts.MediacoreCoordinator,
		previousStreamOptions: mo.None[*StartStreamOptions](),
		preloadedStream:       mo.None[*preloadedStream](),
		acceleratedStartup:    true,
		hooks:                 opts.HookManager,
	}

	ret.releases = opts.Releases
	if opts.Releases != nil {
		ret.autoSelect = opts.Releases.NewAutoSelect(releases.AutoSelectOptions{
			Logger: opts.Logger,
			OnStatus: func(status releases.StreamAutoSelectStatusPayload) {
				opts.WSEventManager.SendEvent(events.StreamAutoSelectStatus, status)
			},
		})
	}

	ret.client = NewClient(ret)
	ret.handler = newHandler(ret)
	return ret
}

func (r *Repository) IsEnabled() bool {
	return r.settings.IsPresent() && r.settings.MustGet().Enabled && r.client != nil
}

func (r *Repository) GetPreviousStreamOptions() (*StartStreamOptions, bool) {
	r.streamActionMu.Lock()
	defer r.streamActionMu.Unlock()

	return r.previousStreamOptions.OrElse(nil), r.previousStreamOptions.IsPresent()
}

// GetAutoSelect is torrent streaming's auto-select (nil without the releases module, mobile/).
func (r *Repository) GetAutoSelect() releases.AutoSelect {
	return r.autoSelect
}

// InitModules sets the settings for the torrentstream module.
// It should be called before any other method, to ensure the module is active.
func (r *Repository) InitModules(settings *models.TorrentstreamSettings, host string, port int) (err error) {
	r.client.Shutdown()

	defer util.HandlePanicInModuleWithError("torrentstream/InitModules", &err)

	if settings == nil {
		r.logger.Error().Msg("torrentstream: Cannot initialize module, no settings provided")
		r.settings = mo.None[Settings]()
		return errors.New("torrentstream: Cannot initialize module, no settings provided")
	}

	s := *settings

	if s.Enabled == false {
		r.logger.Info().Msg("torrentstream: Module is disabled")
		r.Shutdown()
		r.settings = mo.None[Settings]()
		return nil
	}

	r.acceleratedStartup = !s.DisableAcceleratedStartup

	// Set default download directory, which is a temporary directory
	if s.DownloadDir == "" {
		s.DownloadDir = r.getDefaultDownloadPath()
	} else {
		s.DownloadDir = util.ResolvePhysicalPath(s.DownloadDir)
	}
	_ = os.MkdirAll(s.DownloadDir, os.ModePerm) // Create the directory if it doesn't exist

	// DEVNOTE: Commented code below causes error log after initializing the client
	//// Empty the download directory
	//_ = os.RemoveAll(s.DownloadDir)

	if s.StreamingServerPort == 0 {
		s.StreamingServerPort = 43214
	}
	if s.TorrentClientPort == 0 {
		s.TorrentClientPort = 43213
	}
	if s.StreamingServerHost == "" {
		s.StreamingServerHost = "127.0.0.1"
	}

	// Set the settings
	r.settings = mo.Some(Settings{
		TorrentstreamSettings: s,
		Host:                  host,
		Port:                  port,
	})

	// Initialize the torrent client
	err = r.client.initializeClient()
	if err != nil {
		return err
	}

	// Start listening to Mediacore events
	r.listenToMediacoreEvents()

	r.logger.Info().Msg("torrentstream: Module initialized")
	return nil
}

func (r *Repository) HTTPStreamHandler() http.Handler {
	return r.handler
}

func (r *Repository) FailIfNoSettings() error {
	if r.settings.IsAbsent() {
		return errors.New("torrentstream: no settings provided, the module is dormant")
	}
	return nil
}

// Shutdown closes the torrent client and streaming server
// TEST-ONLY
func (r *Repository) Shutdown() {
	r.logger.Debug().Msg("torrentstream: Shutting down module")
	r.client.Shutdown()
}

//// Cleanup shuts down the module and removes the download directory
//func (r *Repository) Cleanup() {
//	if r.settings.IsAbsent() {
//		return
//	}
//	r.client.Close()
//
//	// Remove the download directory
//	downloadDir := r.GetDownloadDir()
//	_ = os.RemoveAll(downloadDir)
//}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (r *Repository) GetDownloadDir() string {
	if r.settings.IsAbsent() {
		return r.getDefaultDownloadPath()
	}
	if r.settings.MustGet().DownloadDir == "" {
		return r.getDefaultDownloadPath()
	}
	return r.settings.MustGet().DownloadDir
}

func (r *Repository) getDefaultDownloadPath() string {
	tempDir := os.TempDir()
	downloadDirPath := filepath.Join(tempDir, "seanime", "torrentstream")
	return downloadDirPath
}

// hookManager is the hook manager the torrent stream's hooks run on: the server's (refactor step S-18b (d)),
// or none when it was built without one (tests).
func (r *Repository) hookManager() hook.Manager {
	return hook.OrNone(r.hooks)
}
