package debridstream

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/platform"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/modules/extensions/contracts/hook"
	releases "seanime/internal/modules/releases/contracts"
	"seanime/internal/shared/eventbus"
	"seanime/internal/shared/logging"
	"seanime/internal/torrents/torrent"
	"seanime/internal/util"
	"seanime/internal/util/result"
	"sync"
	"sync/atomic"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
)

var (
	ErrProviderNotSet = fmt.Errorf("debrid: Provider not set")
)

type (
	Repository struct {
		// stateMu guards provider and settings: a settings save replaces them while starts,
		// the download loop and background searches (prepare the next episode, subtitle
		// translation reads) use them.
		stateMu                sync.RWMutex
		provider               mo.Option[debrid.Provider]
		logger                 *zerolog.Logger
		db                     *db.Database
		settings               *models.DebridSettings
		wsEventManager         events.WSEventManagerInterface
		ctxMap                 *result.Map[string, context.CancelFunc]
		downloadLoopCancelFunc context.CancelFunc
		torrentRepository      *torrent.Repository
		directStreamManager    DirectStreams
		// browserSessions chooses how a browser plays a stream (#100; nil: browsers can't start).
		browserSessions BrowserSessions
		// providers builds the provider adapters (the debrid module, refactor step S-13).
		providers debrid.ProviderFactory

		streamManager       *StreamManager
		completeAnimeCache  *anilistapi.CompleteAnimeCache
		metadataProviderRef *util.Ref[metadata_provider.Provider]
		platformRef         *util.Ref[platform.Platform]

		// releases are the releases module's services (auto-select, file analysis, track probe
		// cache; refactor step S-14). nil: debrid streams can't choose a release (mobile/).
		releases   releases.Releases
		autoSelect releases.AutoSelect

		previousStreamOptions mo.Option[*StartStreamOptions]

		// hooks is the server's hook manager (S-18b (d); nil: no plugin hears them, tests only).
		hooks hook.Manager

		directStreamObserver DirectStreamObserver // Garceslab Anime: viewer sessions

		trackProbeCache releases.TrackProbeCache // Garceslab Anime: subtitle-aware auto-select
		// trackPreferenceFunc reads the requesting profile's TV player languages (profiles-hook,
		// SetTrackPreference); nil: none.
		trackPreferenceFunc atomic.Pointer[TrackPreferenceFunc]
		// streamResolutionFunc reads the requesting profile's preferred resolution (#101,
		// SetStreamResolution); nil: the server's.
		streamResolutionFunc atomic.Pointer[StreamResolutionFunc]
		// ocrTrigger asks for the OCR of a starting file's image subtitles (#100 §5; nil: none).
		ocrTrigger atomic.Pointer[OCRTrigger]
		// tune are the waits, retries and system calls tests shorten or fake (zero: defaults).
		tune tunables

		// Garceslab Anime (subtitle translation, #76): the server's event bus (nil: no events),
		// the releases prepared ahead (prepare.go) and the translation state of a file for the
		// external player link (nil: left out).
		bus            *eventbus.Bus
		prepared       atomic.Pointer[PreparedReleases]
		subtitleStatus atomic.Pointer[SubtitleStatusFunc]
		// bg is the background work that outlives a start (stream_events.go).
		bgOnce sync.Once
		bg     *backgroundWork
	}

	NewRepositoryOptions struct {
		Logger         *zerolog.Logger
		WSEventManager events.WSEventManagerInterface
		Database       *db.Database

		TorrentRepository   *torrent.Repository
		DirectStreamManager DirectStreams
		// BrowserSessions chooses how a browser plays a stream (#100; nil: "browser" starts fail).
		BrowserSessions     BrowserSessions
		MetadataProviderRef *util.Ref[metadata_provider.Provider]
		PlatformRef         *util.Ref[platform.Platform]
		// Providers builds the provider the debrid settings name (the debrid module, passed
		// in by internal/host through core). nil: no provider can be set.
		Providers debrid.ProviderFactory
		// TrackProbeCacheDir keeps the MKV track lists read by the
		// subtitle-aware auto-select (Garceslab Anime; "" = no cache).
		TrackProbeCacheDir string
		// Releases are the releases module's services, passed in by internal/host through core.
		// nil: no auto-select, so a stream can't choose a release (mobile/).
		Releases releases.Releases
		// HookManager is the server's hook manager (S-18b (d)).
		HookManager hook.Manager
		// Bus is the server's event bus: the stream starts publish playback.StreamResolvingTopic
		// and playback.StreamReadyTopic on it (Garceslab Anime; nil: none).
		Bus *eventbus.Bus
	}
)

// errReleasesUnavailable: the server was built without the releases module (mobile/), so a
// stream can't choose a release or its file.
var errReleasesUnavailable = errors.New("choosing a release is not available in this build")

// SetBrowserSessions sets how browsers' starts choose their path (#100). Call it before any start.
func (r *Repository) SetBrowserSessions(b BrowserSessions) { r.browserSessions = b }

func NewRepository(opts *NewRepositoryOptions) (ret *Repository) {
	ret = &Repository{
		provider:       mo.None[debrid.Provider](),
		logger:         opts.Logger,
		wsEventManager: opts.WSEventManager,
		db:             opts.Database,
		settings: &models.DebridSettings{
			Enabled: false,
		},
		torrentRepository:     opts.TorrentRepository,
		platformRef:           opts.PlatformRef,
		providers:             opts.Providers,
		metadataProviderRef:   opts.MetadataProviderRef,
		completeAnimeCache:    anilistapi.NewCompleteAnimeCache(),
		ctxMap:                result.NewMap[string, context.CancelFunc](),
		previousStreamOptions: mo.None[*StartStreamOptions](),
		directStreamManager:   opts.DirectStreamManager,
		browserSessions:       opts.BrowserSessions,
		releases:              opts.Releases,
		hooks:                 opts.HookManager,
		bus:                   opts.Bus,
	}

	ret.streamManager = NewStreamManager(ret)

	if opts.Releases == nil {
		return
	}
	ret.trackProbeCache = opts.Releases.NewTrackProbeCache(opts.TrackProbeCacheDir)
	ret.autoSelect = opts.Releases.NewAutoSelect(releases.AutoSelectOptions{
		Logger: opts.Logger,
		OnStatusCtx: func(ctx context.Context, status releases.StreamAutoSelectStatusPayload) {
			if silentStatus(ctx) { // Garceslab Anime: a search made ahead (prepare.go)
				return
			}
			if clientId := releases.StatusClient(ctx); clientId != "" { // Garceslab Anime: direct stream
				opts.WSEventManager.SendEventTo(clientId, events.StreamAutoSelectStatus, status)
				return
			}
			opts.WSEventManager.SendEvent(events.StreamAutoSelectStatus, status)
		},
	})

	return
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (r *Repository) startOrStopDownloadLoop() {
	// Cancel the previous download loop if it's running
	if r.downloadLoopCancelFunc != nil {
		r.downloadLoopCancelFunc()
	}

	// Start the download loop if the provider is set and enabled
	if r.sett().Enabled && r.prov().IsPresent() {
		ctx, cancel := context.WithCancel(context.Background())
		r.downloadLoopCancelFunc = cancel
		r.launchDownloadLoop(ctx)
	}
}

func (r *Repository) closeProvider() {
	provider, found := r.prov().Get()
	if !found {
		return
	}

	if closer, ok := provider.(interface{ Close() error }); ok {
		if err := closer.Close(); err != nil {
			r.logger.Warn().Err(err).Msg("debrid: Failed to close provider")
		}
	}
}

// InitializeProvider is called each time the settings change
func (r *Repository) InitializeProvider(settings *models.DebridSettings) error {
	r.setSett(settings)

	if !settings.Enabled {
		r.closeProvider()
		r.setProv(mo.None[debrid.Provider]())
		// Stop the download loop if it's running
		r.startOrStopDownloadLoop()
		return nil
	}

	r.closeProvider()

	// The debrid module builds the adapter (refactor step S-13; the switch moved there as is).
	provider := mo.None[debrid.Provider]()
	if r.providers != nil {
		if p, ok := r.providers.NewProvider(settings.Provider); ok {
			provider = mo.Some(p)
		}
	}
	r.setProv(provider)

	if r.prov().IsAbsent() {
		r.logger.Warn().Bool("providerChosen", settings.Provider != "").Msg("debrid: No provider set") // never its name (#100)
		// Stop the download loop if it's running
		r.startOrStopDownloadLoop()
		return nil
	}

	// Authenticate the provider
	err := r.prov().MustGet().Authenticate(r.sett().ApiKey)
	if err != nil {
		r.logger.Err(logging.RedactServiceError(err)).Msg("debrid: Failed to authenticate")
		r.setProv(mo.None[debrid.Provider]())
		// Cancel the download loop if it's running
		if r.downloadLoopCancelFunc != nil {
			r.downloadLoopCancelFunc()
		}
		return err
	}

	// Start the download loop
	r.startOrStopDownloadLoop()

	return nil
}

func (r *Repository) GetProvider() (debrid.Provider, error) {
	p, found := r.prov().Get()
	if !found {
		return nil, ErrProviderNotSet
	}

	return p, nil
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// AddAndQueueTorrent adds a torrent to the debrid service and queues it for automatic download
func (r *Repository) AddAndQueueTorrent(opts debrid.AddTorrentOptions, destination string, mId int) (string, error) {
	hTorrentItemId, err := triggerOnAddTorrentRequestedHook(r.hookManager(), &opts, &destination, &mId)
	if err != nil {
		return "", err
	}

	if !filepath.IsAbs(destination) {
		return "", fmt.Errorf("debrid: Failed to add torrent, destination must be an absolute path")
	}

	provider, err := r.GetProvider()
	if err != nil {
		return "", err
	}

	torrentItemId := hTorrentItemId
	if torrentItemId == "" {
		// Add the torrent to the debrid service
		torrentItemId, err = provider.AddTorrent(opts)
		if err != nil {
			return "", err
		}
	}

	// Add the torrent item to the database (so it can be downloaded automatically once it's ready)
	// We ignore the error since it's non-critical
	_ = r.db.UpsertDebridTorrentItem(&models.DebridTorrentItem{
		TorrentItemID: torrentItemId,
		Destination:   destination,
		Provider:      provider.GetSettings().ID,
		MediaId:       mId,
	})

	event := &DebridAddTorrentEvent{
		Options:       opts,
		Destination:   destination,
		MediaID:       mId,
		TorrentItemID: torrentItemId,
	}

	_ = r.hookManager().OnDebridAddTorrent().Trigger(event)

	return torrentItemId, nil
}

func triggerOnAddTorrentRequestedHook(hooks hook.Manager, opts *debrid.AddTorrentOptions, destination *string, mediaID *int) (string, error) {
	requestedEvent := &DebridAddTorrentRequestedEvent{
		Options:     *opts,
		Destination: *destination,
		MediaID:     *mediaID,
	}

	if err := hooks.OnDebridAddTorrentRequested().Trigger(requestedEvent); err != nil {
		return "", err
	}

	*opts = requestedEvent.Options
	*destination = requestedEvent.Destination
	*mediaID = requestedEvent.MediaID

	if requestedEvent.DefaultPrevented {
		if requestedEvent.TorrentItemID == "" {
			return "", fmt.Errorf("debrid: add torrent prevented by hook without torrent item id")
		}
		return requestedEvent.TorrentItemID, nil
	}

	return "", nil
}

// GetTorrentInfo retrieves information about a torrent.
// This is used for file section for debrid streaming.
// On Real Debrid, this adds the torrent to the user's account.
func (r *Repository) GetTorrentInfo(opts debrid.GetTorrentInfoOptions) (*debrid.TorrentInfo, error) {
	provider, err := r.GetProvider()
	if err != nil {
		return nil, err
	}

	torrentInfo, err := provider.GetTorrentInfo(opts)
	if err != nil {
		return nil, err
	}

	// Remove non-video files
	torrentInfo.Files = filterVideoFiles(torrentInfo.Files)

	return torrentInfo, nil
}

func (r *Repository) HasProvider() bool {
	return r.prov().IsPresent()
}

func (r *Repository) GetSettings() *models.DebridSettings {
	return r.sett()
}

func (r *Repository) IsDownloadActive(itemID string) bool {
	if r.ctxMap == nil {
		return false
	}

	return r.ctxMap.Has(itemID)
}

// CancelDownload cancels the download for the given item ID
func (r *Repository) CancelDownload(itemID string) error {
	cancelFunc, found := r.ctxMap.Get(itemID)
	if !found {
		return fmt.Errorf("no download found for item ID: %s", itemID)
	}

	// Call the cancel function to cancel the download
	if cancelFunc != nil {
		cancelFunc()
	}

	r.ctxMap.Delete(itemID)

	// Notify that the download has been cancelled
	r.wsEventManager.SendEvent(events.DebridDownloadProgress, map[string]interface{}{
		"status": "cancelled",
		"itemID": itemID,
	})

	return nil
}

func (r *Repository) StartStream(ctx context.Context, opts *StartStreamOptions) error {
	return r.streamManager.startStream(ctx, opts)
}

// GetStreamURL returns the URL of the relayed stream (upstream's single stream).
func (r *Repository) GetStreamURL() (string, bool) {
	u := r.streamManager.streamURL("")
	return u, u != ""
}

// GetStreamURLFor returns the URL of the client's direct stream, else the relayed one.
func (r *Repository) GetStreamURLFor(clientId string) (string, bool) {
	u := r.streamManager.streamURL(clientId)
	return u, u != ""
}

// CancelStream cancels the relayed stream (upstream behaviour). Direct streams
// of other clients keep going.
func (r *Repository) CancelStream(opts *CancelStreamOptions) {
	r.streamManager.cancelStream(opts)
}

// CancelStreamFor cancels the direct stream of clientId if it has one, else the
// relayed stream (Garceslab Anime).
func (r *Repository) CancelStreamFor(clientId string, opts *CancelStreamOptions) {
	if r.streamManager.cancelClientStream(clientId, opts) {
		return
	}
	r.streamManager.cancelStream(opts)
}

// CancelDirectStream cancels the direct stream of clientId, if any, and reports
// whether there was one. The relayed stream is never touched.
func (r *Repository) CancelDirectStream(clientId string, opts *CancelStreamOptions) bool {
	return r.streamManager.cancelClientStream(clientId, opts)
}

// CancelDirectStreamOf cancels the direct stream of clientId only if it was started for viewer
// session sessionId (playback.WithViewerSession) or without a session (a plugin's start), and
// reports whether it did (#256).
func (r *Repository) CancelDirectStreamOf(clientId, sessionId string, opts *CancelStreamOptions) bool {
	return r.streamManager.cancelClientStreamOf(clientId, sessionId, opts)
}

// DirectStreamClientIds returns the clients with a direct stream.
func (r *Repository) DirectStreamClientIds() []string {
	return r.streamManager.directClientIds()
}

// SetProviderForTesting installs a provider without settings (tests and the
// phase 2 E2E harness use fakes; no debrid service is called).
func (r *Repository) SetProviderForTesting(p debrid.Provider) {
	r.setProv(mo.Some(p))
	r.setSett(&models.DebridSettings{Enabled: true, Provider: p.GetSettings().ID})
}

// SetDirectStreamObserver sets who hears how direct streams went (viewer sessions).
func (r *Repository) SetDirectStreamObserver(f DirectStreamObserver) {
	r.directStreamObserver = f
}

func (r *Repository) GetPreviousStreamOptions() (*StartStreamOptions, bool) {
	r.streamManager.mu.Lock()
	defer r.streamManager.mu.Unlock()
	return r.previousStreamOptions.Get()
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// hookManager is the hook manager the debrid client's hooks run on: the server's (refactor step S-18b (d)),
// or none when it was built without one (tests).
func (r *Repository) hookManager() hook.Manager {
	return hook.OrNone(r.hooks)
}

func (r *Repository) prov() mo.Option[debrid.Provider] {
	r.stateMu.RLock()
	defer r.stateMu.RUnlock()
	return r.provider
}

func (r *Repository) setProv(p mo.Option[debrid.Provider]) {
	r.stateMu.Lock()
	r.provider = p
	r.stateMu.Unlock()
}

func (r *Repository) sett() *models.DebridSettings {
	r.stateMu.RLock()
	defer r.stateMu.RUnlock()
	return r.settings
}

func (r *Repository) setSett(s *models.DebridSettings) {
	r.stateMu.Lock()
	r.settings = s
	r.stateMu.Unlock()
}
