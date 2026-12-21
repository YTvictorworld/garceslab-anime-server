package continuity

import (
	"context"
	"seanime/internal/modules/extensions/contracts/hook"
	"seanime/internal/shared/eventbus"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
	"seanime/internal/database/db"
	"seanime/internal/util/filecache"
	"sync"
	"time"
)

type (
	// Manager is used to manage the user's viewing history across different media types.
	Manager struct {
		fileCacher                  *filecache.Cacher
		db                          *db.Database
		watchHistoryFileCacheBucket *filecache.Bucket

		externalPlayerEpisodeDetails mo.Option[*ExternalPlayerEpisodeDetails]

		logger   *zerolog.Logger
		settings *Settings
		mu       sync.RWMutex
		// updateMu serializes the read-modify-write of the history (updates and deletes). It is
		// not held while the "item updated" hook runs.
		updateMu sync.Mutex

		// profiles-hook: pluggable history storage (see store.go)
		store         HistoryStore
		backgroundCtx func() context.Context
		settingsFor   func(ctx context.Context) *Settings

		// hooks is the server's hook manager (S-18b (d); nil: no plugin hears them, tests only).
		hooks hook.Manager
		// bus carries the episode progress events (progress_event.go; nil: none).
		bus *eventbus.Bus
	}
)

type (
	NewManagerOptions struct {
		FileCacher *filecache.Cacher
		Logger     *zerolog.Logger
		Database   *db.Database
		// HookManager is the server's hook manager (S-18b (d)).
		HookManager hook.Manager
		// Bus is the server's event bus: each update publishes library.EpisodeProgressEvent
		// (Garceslab Anime; nil: none).
		Bus *eventbus.Bus
	}
)

// NewManager creates a new Manager, it should be initialized once.
func NewManager(opts *NewManagerOptions) *Manager {
	watchHistoryFileCacheBucket := filecache.NewBucket(WatchHistoryBucketName, time.Hour*24*99999)

	ret := &Manager{
		fileCacher:                  opts.FileCacher,
		logger:                      opts.Logger,
		db:                          opts.Database,
		watchHistoryFileCacheBucket: &watchHistoryFileCacheBucket,
		settings: &Settings{
			WatchContinuityEnabled: false,
		},
		externalPlayerEpisodeDetails: mo.None[*ExternalPlayerEpisodeDetails](),
		hooks:                        opts.HookManager,
		bus:                          opts.Bus,
	}
	ret.store = &fileCacheHistoryStore{fileCacher: opts.FileCacher, bucket: &watchHistoryFileCacheBucket} // profiles-hook

	ret.logger.Info().Msg("continuity: Initialized manager")

	return ret
}

// SetSettings should be called after initializing the Manager.
func (m *Manager) SetSettings(settings *Settings) {
	if m == nil || settings == nil {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings = settings
}

// GetSettings returns the current settings.
func (m *Manager) GetSettings() *Settings {
	if m == nil {
		return nil
	}

	return m.GetSettingsCtx(m.background()) // profiles-hook: per-profile switch
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (m *Manager) SetExternalPlayerEpisodeDetails(details *ExternalPlayerEpisodeDetails) {
	if m == nil || details == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.externalPlayerEpisodeDetails = mo.Some(details)
}

// hookManager is the hook manager the watch history's hooks run on.
func (m *Manager) hookManager() hook.Manager {
	return hook.OrNone(m.hooks)
}
