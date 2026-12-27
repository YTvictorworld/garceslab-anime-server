package mediastream

import (
	"errors"
	"os"
	"path/filepath"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/modules/playback/infrastructure/transcoder/cassette"
	"seanime/internal/modules/playback/infrastructure/transcoder/videofile"
	"seanime/internal/player"
	"seanime/internal/util/filecache"
	"sync"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
)

type (
	Repository struct {
		transcoder           mo.Option[*cassette.Cassette]
		settings             mo.Option[*models.MediastreamSettings]
		playbackManager      *PlaybackManager
		mediaInfoExtractor   *videofile.MediaInfoExtractor
		logger               *zerolog.Logger
		wsEventManager       events.WSEventManagerInterface
		mediacoreCoordinator player.Coordinator
		fileCacher           *filecache.Cacher
		reqMu                sync.Mutex
		// stateMu guards settings, transcoder, cacheDir and transcodeDir: a settings save restarts
		// the transcoder (InitializeModules) while the player's requests read them. initMu
		// serializes the restarts (destroy the old cassette, build the new one), which a settings
		// save and a transcode request both do.
		stateMu      sync.RWMutex
		initMu       sync.Mutex
		cacheDir     string // where attachments are stored
		transcodeDir string // where stream segments are stored
		dataDir      string // the app data folder (playbackDir's fallback)

		// playbackCassette is the browsers' playback sessions' converter (playback_cassette.go),
		// guarded by playbackMu.
		playbackMu       sync.Mutex
		playbackCassette *cassette.Cassette
		// disk is the segments' disk budget shared by both converters (the local files' and the
		// playback sessions'), so its total cap holds for the server.
		disk *cassette.DiskBudget
		// onSettingsChanged runs after each settings (re)load (SetOnSettingsChanged).
		onSettingsChanged func()

		// beforeTranscoderRestart, when set (tests only), runs at the start of every transcoder
		// restart, before it waits for its turn (initMu).
		beforeTranscoderRestart func()
	}

	NewRepositoryOptions struct {
		Logger               *zerolog.Logger
		WSEventManager       events.WSEventManagerInterface
		MediacoreCoordinator player.Coordinator
		FileCacher           *filecache.Cacher
		// DataDir is the app data folder: playbackDir's fallback before the transcode folder is
		// known (#100).
		DataDir string
	}
)

func NewRepository(opts *NewRepositoryOptions) *Repository {
	ret := &Repository{
		logger:               opts.Logger,
		settings:             mo.None[*models.MediastreamSettings](),
		transcoder:           mo.None[*cassette.Cassette](),
		wsEventManager:       opts.WSEventManager,
		mediacoreCoordinator: opts.MediacoreCoordinator,
		fileCacher:           opts.FileCacher,
		disk:                 cassette.NewDiskBudget(0, 0),
		dataDir:              opts.DataDir,
		mediaInfoExtractor:   videofile.NewMediaInfoExtractor(opts.FileCacher, opts.Logger),
	}
	ret.playbackManager = NewPlaybackManager(ret)

	if opts.MediacoreCoordinator != nil {
		opts.MediacoreCoordinator.RegisterEventCallback(func(event player.Event) bool {
			switch e := event.(type) {
			case *player.TerminatedEvent:
				if ret.TranscoderIsInitialized() {
					opts.Logger.Debug().Str("clientId", e.Session.ClientID).Msg("mediastream: Received TerminatedEvent, killing transcoder")
					ret.ShutdownTranscodeStream(e.Session.ClientID)
				}
			}
			return true
		})
	}

	return ret
}

func (r *Repository) IsInitialized() bool {
	return r.currentSettings().IsPresent()
}

// currentSettings returns the settings the transcoder was last started with.
func (r *Repository) currentSettings() mo.Option[*models.MediastreamSettings] {
	r.stateMu.RLock()
	defer r.stateMu.RUnlock()
	return r.settings
}

// currentTranscoder returns the running cassette (false: transcoding is off or restarting).
func (r *Repository) currentTranscoder() (*cassette.Cassette, bool) {
	r.stateMu.RLock()
	defer r.stateMu.RUnlock()
	return r.transcoder.Get()
}

// takeTranscoder removes the running cassette and returns it, for its caller to destroy.
func (r *Repository) takeTranscoder() (*cassette.Cassette, bool) {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	tc, ok := r.transcoder.Get()
	r.transcoder = mo.None[*cassette.Cassette]()
	return tc, ok
}

// dirs returns where the attachments and the stream segments are stored.
func (r *Repository) dirs() (cacheDir string, transcodeDir string) {
	r.stateMu.RLock()
	defer r.stateMu.RUnlock()
	return r.cacheDir, r.transcodeDir
}

func (r *Repository) OnCleanup() {

}

// InitializeModules (re)starts the module with settings, with its default executable paths filled
// in (models.MediastreamSettings.WithDefaultExecutablePaths). It keeps its own copy and doesn't change settings.
func (r *Repository) InitializeModules(settings *models.MediastreamSettings, cacheDir string, transcodeDir string) {
	if settings == nil {
		r.logger.Error().Msg("mediastream: Settings not present")
		return
	}
	// Create the temp directory
	err := os.MkdirAll(transcodeDir, 0755)
	if err != nil {
		r.logger.Error().Err(err).Msg("mediastream: Failed to create transcode directory")
	}

	// The caller's value may be the cached settings value, shared by every reader: work on a copy
	// (#205).
	settings = settings.WithDefaultExecutablePaths()

	// Set the settings
	r.stateMu.Lock()
	r.settings = mo.Some[*models.MediastreamSettings](settings)

	r.cacheDir = cacheDir
	r.transcodeDir = transcodeDir
	r.stateMu.Unlock()

	// Initialize the transcoder
	if ok := r.initializeTranscoder(); ok {
	}

	r.logger.Info().Msg("mediastream: Module initialized")
	r.stateMu.RLock()
	changed := r.onSettingsChanged
	r.stateMu.RUnlock()
	if changed != nil {
		changed()
	}
}

// CacheWasCleared should be called when the cache directory is manually cleared.
func (r *Repository) CacheWasCleared() {
	r.playbackManager.mediaContainers.Clear()
}

func (r *Repository) ClearTranscodeDir() {
	r.reqMu.Lock()
	defer r.reqMu.Unlock()

	r.logger.Trace().Msg("mediastream: Clearing transcode directory")

	// Empty the transcode directory
	_, transcodeDir := r.dirs()
	if transcodeDir != "" {
		files, err := os.ReadDir(transcodeDir)
		if err != nil {
			r.logger.Error().Err(err).Msg("mediastream: Failed to read transcode directory")
			return
		}

		for _, file := range files {
			err = os.RemoveAll(filepath.Join(transcodeDir, file.Name()))
			if err != nil {
				r.logger.Error().Err(err).Msg("mediastream: Failed to remove file from transcode directory")
			}
		}
	}

	r.logger.Debug().Msg("mediastream: Transcode directory cleared")

	r.playbackManager.mediaContainers.Clear()
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Transcode
//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (r *Repository) TranscoderIsInitialized() bool {
	r.stateMu.RLock()
	defer r.stateMu.RUnlock()
	return r.settings.IsPresent() && r.transcoder.IsPresent()
}

func (r *Repository) RequestTranscodeStream(filepath string, clientId string) (ret *MediaContainer, err error) {
	r.reqMu.Lock()
	defer r.reqMu.Unlock()

	r.logger.Debug().Str("filepath", filepath).Msg("mediastream: Transcode stream requested")

	if !r.IsInitialized() {
		return nil, errors.New("module not initialized")
	}

	// Reinitialize the transcoder for each new transcode request
	if ok := r.initializeTranscoder(); !ok {
		return nil, errors.New("real-time transcoder not initialized, check your settings")
	}

	ret, err = r.playbackManager.RequestPlayback(filepath, StreamTypeTranscode)

	return
}

func (r *Repository) RequestPreloadTranscodeStream(filepath string) (err error) {
	r.logger.Debug().Str("filepath", filepath).Msg("mediastream: Transcode stream preloading requested")

	if !r.IsInitialized() {
		return errors.New("module not initialized")
	}

	_, err = r.playbackManager.PreloadPlayback(filepath, StreamTypeTranscode)

	return
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Direct Play
//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (r *Repository) RequestDirectPlay(filepath string, clientId string) (ret *MediaContainer, err error) {
	r.reqMu.Lock()
	defer r.reqMu.Unlock()

	r.logger.Debug().Str("filepath", filepath).Msg("mediastream: Direct play requested")

	if !r.IsInitialized() {
		return nil, errors.New("module not initialized")
	}

	ret, err = r.playbackManager.RequestPlayback(filepath, StreamTypeDirect)

	return
}

func (r *Repository) RequestPreloadDirectPlay(filepath string) (err error) {
	r.logger.Debug().Str("filepath", filepath).Msg("mediastream: Direct stream preloading requested")

	if !r.IsInitialized() {
		return errors.New("module not initialized")
	}

	_, err = r.playbackManager.PreloadPlayback(filepath, StreamTypeDirect)

	return
}

///////////////////////////////////////////////////////////////////////////////////////////////

// initializeTranscoder destroys the running transcoder and starts a new one with the current
// settings. It reads them once it holds initMu: settings read before could be older than a save
// that restarted the transcoder meanwhile, and would replace its transcoder with an old one (#246).
func (r *Repository) initializeTranscoder() bool {
	if r.beforeTranscoderRestart != nil {
		r.beforeTranscoderRestart()
	}
	r.initMu.Lock()
	defer r.initMu.Unlock()

	settings := r.currentSettings()

	// Destroy the old transcoder if it exists
	if tc, ok := r.takeTranscoder(); ok {
		tc.Destroy()
	}

	// If the transcoder is not enabled, don't initialize the transcoder
	if settings.IsAbsent() || !settings.MustGet().TranscodeEnabled {
		return false
	}

	// If the temp directory is not set, don't initialize the transcoder
	_, transcodeDir := r.dirs()
	if transcodeDir == "" {
		r.logger.Error().Msg("mediastream: Transcode directory not set, could not initialize transcoder")
		return false
	}

	opts := &cassette.NewCassetteOptions{
		Logger:                r.logger,
		HwAccelKind:           settings.MustGet().TranscodeHwAccel,
		Preset:                settings.MustGet().TranscodePreset,
		FfmpegPath:            settings.MustGet().FfmpegPath,
		FfprobePath:           settings.MustGet().FfprobePath,
		HwAccelCustomSettings: settings.MustGet().TranscodeHwAccelCustomSettings,
		TempOutDir:            transcodeDir,
		FFprobe:               r.mediaInfoExtractor.FFprobe(),
		DiskBudget:            r.disk,
	}

	tc, err := cassette.New(opts)
	if err != nil {
		r.logger.Error().Err(err).Msg("mediastream: Failed to initialize cassette")
		return false
	}

	r.playbackManager.mediaContainers.Clear()

	r.logger.Info().Msg("mediastream: Cassette module initialized")
	r.stateMu.Lock()
	r.transcoder = mo.Some[*cassette.Cassette](tc)
	r.stateMu.Unlock()

	return true
}
