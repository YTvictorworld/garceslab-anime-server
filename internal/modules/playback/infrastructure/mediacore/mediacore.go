package mediacore

import (
	"context"
	"fmt"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/database/models"
	"seanime/internal/modules/catalog/contracts/platform"
	continuity "seanime/internal/modules/library/contracts/continuity"
	"seanime/internal/player"
	"seanime/internal/util"
	"seanime/internal/util/result"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
)

type Coordinator struct {
	logger                     *zerolog.Logger
	continuityManager          continuity.Manager
	metadataProviderRef        *util.Ref[metadata_provider.Provider]
	platformRef                *util.Ref[platform.Platform]
	refreshAnimeCollectionFunc func()
	isOfflineRef               *util.Ref[bool]

	backends map[player.Target]Backend

	mu                   sync.RWMutex
	session              player.SessionKey
	activeTarget         player.Target
	activePlaybackState  *player.PlaybackState
	activePlaybackStatus *player.PlaybackStatus
	activePlaybackInfo   *player.PlaybackInfo

	settingsMu sync.RWMutex
	settings   *models.Settings

	subscribers *result.Map[string, *Subscriber]
	eventBus    chan player.Event
	stopCh      chan struct{}
	startOnce   sync.Once
	effectsOnce sync.Once

	// ctx is cancelled by Close; the work the coordinator starts (progress updates) uses it.
	ctx    context.Context
	cancel context.CancelFunc

	// lifeMu guards the goroutines the coordinator owns (see goTracked). Close signals them to
	// stop; Shutdown also waits until none is left (#279).
	lifeMu    sync.Mutex
	closing   bool
	active    int
	running   map[string]int // the owned goroutines still running, by name (for Shutdown's log)
	idle      chan struct{}  // closed once Close has been called and no owned goroutine is left
	closeOnce sync.Once

	// backendEventHook runs for each backend event, under mu (a seam for tests, set before the
	// first event; nil in production).
	backendEventHook func(ev player.Event)
}

type Subscriber struct {
	id      string
	eventCh chan player.Event
	// mu makes closing the channel and sending to it exclusive: a send never hits a closed channel.
	mu     sync.RWMutex
	closed atomic.Bool
	// done is closed first by close: a send waiting for a full channel gives up at once, so
	// close (and Unsubscribe) never wait for it.
	done     chan struct{}
	doneOnce sync.Once
}

func newSubscriber(id string) *Subscriber {
	return &Subscriber{id: id, eventCh: make(chan player.Event, 100), done: make(chan struct{})}
}

// close closes the subscriber's channel once.
func (s *Subscriber) close() {
	s.doneOnce.Do(func() { close(s.done) })
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed.Swap(true) {
		return
	}
	close(s.eventCh)
}

// send delivers the event; a critical event waits up to a second (or until stop is closed, or
// the subscriber is closed). It reports false when a critical event could not be delivered in
// time.
func (s *Subscriber) send(event player.Event, stop <-chan struct{}) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed.Load() {
		return true
	}
	if !event.IsCritical() {
		select {
		case s.eventCh <- event:
		default:
		}
		return true
	}
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case s.eventCh <- event:
		return true
	case <-stop:
		return true
	case <-s.done:
		return true
	case <-timer.C:
		return false
	}
}

func (s *Subscriber) Events() <-chan player.Event { return s.eventCh }
func (s *Subscriber) GetID() string               { return s.id }

type NewCoordinatorOptions struct {
	Logger                     *zerolog.Logger
	MetadataProviderRef        *util.Ref[metadata_provider.Provider]
	ContinuityManager          continuity.Manager
	PlatformRef                *util.Ref[platform.Platform]
	RefreshAnimeCollectionFunc func()
	IsOfflineRef               *util.Ref[bool]
	Backends                   map[player.Target]Backend
}

func NewCoordinator(opts NewCoordinatorOptions) *Coordinator {
	c := &Coordinator{
		logger:                     opts.Logger,
		metadataProviderRef:        opts.MetadataProviderRef,
		continuityManager:          opts.ContinuityManager,
		platformRef:                opts.PlatformRef,
		refreshAnimeCollectionFunc: opts.RefreshAnimeCollectionFunc,
		isOfflineRef:               opts.IsOfflineRef,
		backends:                   opts.Backends,
		subscribers:                result.NewMap[string, *Subscriber](),
		eventBus:                   make(chan player.Event, 100),
		stopCh:                     make(chan struct{}),
		running:                    make(map[string]int),
		idle:                       make(chan struct{}),
	}
	c.ctx, c.cancel = context.WithCancel(context.Background())

	c.Start()
	return c
}

func (c *Coordinator) Start() {
	c.startOnce.Do(func() {
		// Listen to each backend's events in a separate goroutine
		for _, b := range c.backends {
			c.goTracked("backend listener", func() { c.listenToBackendEvents(b) })
		}

		c.goTracked("event loop", func() {
			for {
				select {
				case <-c.stopCh:
					return
				case event := <-c.eventBus:
					safely("dispatch", func() { c.dispatch(event) })
				}
			}
		})
	})
}

// goTracked runs fn on a goroutine Shutdown waits for; name says what it is in Shutdown's log.
// Once Close has been called it runs nothing and returns false.
func (c *Coordinator) goTracked(name string, fn func()) bool {
	c.lifeMu.Lock()
	if c.closing {
		c.lifeMu.Unlock()
		return false
	}
	c.active++
	c.running[name]++
	c.lifeMu.Unlock()

	go func() {
		defer func() {
			c.lifeMu.Lock()
			c.active--
			if c.running[name]--; c.running[name] == 0 {
				delete(c.running, name)
			}
			if c.closing && c.active == 0 {
				close(c.idle)
			}
			c.lifeMu.Unlock()
		}()
		// A panic ends this goroutine (still counted out above), not the server. The loops also
		// recover per event (safely), so one bad event doesn't stop them.
		defer util.HandlePanicInModuleThen("mediacore/"+name, func() {})
		fn()
	}()
	return true
}

// safely runs fn, logging a panic instead of letting it end the loop that called it: the
// coordinator's loops go on with the next event.
func safely(what string, fn func()) {
	defer util.HandlePanicInModuleThen("mediacore/"+what, func() {})
	fn()
}

// Close tells the coordinator to stop and returns at once: it cancels the work it started (the
// progress updates), stops the event loop and the backend listeners, and closes the backends
// and every subscriber, which ends the shared effects and the event callbacks. It never waits,
// so any goroutine can call it, an event callback included, and more than once. Shutdown also
// waits for that work to end (#279).
func (c *Coordinator) Close() error {
	c.closeOnce.Do(func() {
		c.lifeMu.Lock()
		c.closing = true
		if c.active == 0 {
			close(c.idle)
		}
		c.lifeMu.Unlock()

		c.cancel()
		close(c.stopCh)

		// Close all backends
		for _, b := range c.backends {
			_ = b.Close()
		}

		// The effects and the event callbacks read a subscriber: closing it ends them.
		for _, sub := range c.subscribers.Values() {
			c.subscribers.Delete(sub.id)
			sub.close()
		}
	})
	return nil
}

// Shutdown calls Close, then waits until every goroutine the coordinator owns has ended (the
// backend listeners, the event loop, the shared effects with their watch history writes, the
// progress updates and the event callbacks), or until ctx is done. In that case it logs what is
// still running and returns ctx's error: a stuck event callback must not hang the server's
// shutdown. Don't call it from an event callback: it would wait for that callback until ctx ends.
func (c *Coordinator) Shutdown(ctx context.Context) error {
	_ = c.Close()
	select {
	case <-c.idle:
		return nil
	case <-ctx.Done():
	}

	c.lifeMu.Lock()
	still := make([]string, 0, len(c.running))
	for name, n := range c.running {
		still = append(still, fmt.Sprintf("%s x%d", name, n))
	}
	c.lifeMu.Unlock()
	if len(still) == 0 { // ended right as ctx did
		return nil
	}
	slices.Sort(still)
	c.logger.Warn().Strs("stillRunning", still).Msg("mediacore: gave up waiting for the coordinator to stop")
	return ctx.Err()
}

func (c *Coordinator) SetSettings(settings *models.Settings) {
	c.settingsMu.Lock()
	c.settings = settings
	c.settingsMu.Unlock()
}

// Subscribe returns a subscriber for the coordinator's events. After Close, its channel is
// already closed.
func (c *Coordinator) Subscribe(id string) player.Subscriber {
	return c.subscribe(id)
}

func (c *Coordinator) subscribe(id string) *Subscriber {
	sub := newSubscriber(id)

	// Under lifeMu: Close either sees this subscriber or it is created closed.
	c.lifeMu.Lock()
	defer c.lifeMu.Unlock()
	if c.closing {
		sub.close()
		return sub
	}
	if previous, ok := c.subscribers.Pop(id); ok {
		previous.close()
	}
	c.subscribers.Set(id, sub)
	return sub
}

func (c *Coordinator) Unsubscribe(id string) {
	if sub, ok := c.subscribers.Pop(id); ok {
		sub.close()
	}
}

func (c *Coordinator) RegisterEventCallback(callback func(player.Event) bool) func() {
	id := uuid.NewString()
	sub := c.subscribe(id)
	var once sync.Once
	cancel := func() { once.Do(func() { c.Unsubscribe(id) }) }
	c.goTracked("event callback", func() {
		defer cancel()
		for event := range sub.Events() {
			keep := true
			// A panicking callback misses that event only: it keeps hearing the next ones.
			safely("event callback", func() { keep = callback(event) })
			if !keep {
				return
			}
		}
	})
	return cancel
}

func (c *Coordinator) GetActiveSession() (player.SessionKey, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.session, c.session.PlaybackID != ""
}

func (c *Coordinator) GetActivePlaybackState() (player.PlaybackState, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.activePlaybackState == nil {
		return player.PlaybackState{}, false
	}
	return *c.activePlaybackState, true
}

func (c *Coordinator) GetActivePlaybackStatus() (player.PlaybackStatus, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.activePlaybackStatus == nil {
		return player.PlaybackStatus{}, false
	}
	return *c.activePlaybackStatus, true
}

func (c *Coordinator) Execute(session player.SessionKey, cmd player.Command) error {
	backend, ok := c.backends[session.Target]
	if !ok {
		return fmt.Errorf("unknown target backend: %s", session.Target)
	}

	c.mu.RLock()
	activeSession := c.session
	c.mu.RUnlock()

	if activeSession.PlaybackID != "" && activeSession.PlaybackID != session.PlaybackID {
		return fmt.Errorf("session mismatch or stale command: expected playback ID %s, got %s", activeSession.PlaybackID, session.PlaybackID)
	}

	return backend.Execute(session, cmd)
}

func (c *Coordinator) Terminate(session player.SessionKey) {
	backend, ok := c.backends[session.Target]
	if !ok {
		return
	}
	backend.Terminate(session)
}

func (c *Coordinator) GetSession() (player.SessionKey, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.session, c.session.ClientID != ""
}

func (c *Coordinator) GetActivePlaybackInfo() (*player.PlaybackInfo, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.activePlaybackInfo != nil {
		return c.activePlaybackInfo, true
	}
	if c.activePlaybackState != nil {
		return c.activePlaybackState.PlaybackInfo, true
	}
	return nil, false
}

func (c *Coordinator) OpenAndAwait(target player.Target, clientID, state string) {
	c.mu.Lock()
	c.activeTarget = target
	c.session = player.SessionKey{
		Target:     target,
		ClientID:   clientID,
		PlaybackID: "",
	}
	c.activePlaybackState = nil
	c.activePlaybackStatus = nil
	c.activePlaybackInfo = nil
	c.mu.Unlock()

	backend, ok := c.backends[target]
	if ok {
		backend.OpenAndAwait(clientID, state)
	}
}

func (c *Coordinator) AbortOpen(target player.Target, clientID, reason string) {
	backend, ok := c.backends[target]
	if ok {
		backend.AbortOpen(clientID, reason)
	}
}

func (c *Coordinator) Watch(target player.Target, clientID string, info *player.PlaybackInfo) {
	if info == nil {
		return
	}
	c.populatePluginInfoFields(info)
	c.restoreContinuity(info)
	c.mu.Lock()
	c.activeTarget = target
	c.session = player.SessionKey{
		Target:     target,
		ClientID:   clientID,
		PlaybackID: info.ID,
	}
	c.activePlaybackInfo = info
	c.mu.Unlock()

	backend, ok := c.backends[target]
	if ok {
		backend.Watch(clientID, info)
	}
}

func (c *Coordinator) Error(target player.Target, clientID string, err error) {
	backend, ok := c.backends[target]
	if ok {
		backend.Error(clientID, err)
	}
}

func (c *Coordinator) PullStatus() (player.PlaybackStatus, bool) {
	c.mu.RLock()
	target := c.activeTarget
	c.mu.RUnlock()

	backend, ok := c.backends[target]
	if !ok {
		return player.PlaybackStatus{}, false
	}
	return backend.PullStatus()
}

func (c *Coordinator) GetPlaylist() (*player.PlaylistState, bool) {
	c.mu.RLock()
	target := c.activeTarget
	c.mu.RUnlock()

	backend, ok := c.backends[target]
	if !ok {
		return nil, false
	}
	return backend.GetPlaylist()
}

func (c *Coordinator) GetSkipData() (*player.SkipData, bool) {
	c.mu.RLock()
	target := c.activeTarget
	c.mu.RUnlock()

	backend, ok := c.backends[target]
	if !ok {
		return nil, false
	}
	return backend.GetSkipData()
}

func (c *Coordinator) SetSkipData(data *player.SkipData) {
	c.mu.RLock()
	target := c.activeTarget
	session := c.session
	c.mu.RUnlock()

	if target != "" && session.ClientID != "" {
		_ = c.Execute(session, player.Command{Type: player.CommandSetSkipData, Payload: data})
	}
}

func (c *Coordinator) ClearSkipData() {
	c.mu.RLock()
	target := c.activeTarget
	session := c.session
	c.mu.RUnlock()

	if target != "" && session.ClientID != "" {
		_ = c.Execute(session, player.Command{Type: player.CommandClearSkipData, Payload: nil})
	}
}

func (c *Coordinator) dispatch(event player.Event) {
	c.subscribers.Range(func(id string, sub *Subscriber) bool {
		if !sub.send(event, c.stopCh) {
			c.logger.Warn().Str("subscriber", id).Msg("mediacore: subscriber blocked a critical event")
		}
		return true
	})
}

// listenToBackendEvents handles the backend's events until its channel closes or Close is called.
func (c *Coordinator) listenToBackendEvents(b Backend) {
	events := b.Events()
	for {
		select {
		case <-c.stopCh:
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			safely("handleBackendEvent", func() { c.handleBackendEvent(ev) })
		}
	}
}

// applyBackendEvent updates the session and the cached state for ev under c.mu (released by defer,
// so a panic recovered by the listener leaves it free). It returns false for an event of another or
// an older session, which is dropped, and the states the caller acts on once the lock is released.
func (c *Coordinator) applyBackendEvent(ev player.Event) (finalState *player.PlaybackState, finalStatus *player.PlaybackStatus, completedState *player.PlaybackState, ok bool) {
	key := ev.GetSessionKey()

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.backendEventHook != nil {
		c.backendEventHook(ev)
	}
	_, isLoaded := ev.(*player.PlaybackLoadedEvent)
	if c.session.Target != key.Target || c.session.ClientID != key.ClientID {
		if c.session.Target == "" && isLoaded {
			c.activeTarget = key.Target
			c.session = player.SessionKey{
				Target:     key.Target,
				ClientID:   key.ClientID,
				PlaybackID: key.PlaybackID,
			}
		} else {
			return nil, nil, nil, false
		}
	}

	// A PlaybackLoadedEvent starts a new session, it takes over instead of being rejected as stale.
	// Otherwise a client that plays the next episode without terminating the previous one is ignored.
	if isLoaded && key.PlaybackID != "" && c.session.PlaybackID != key.PlaybackID {
		c.session.PlaybackID = key.PlaybackID
		c.activePlaybackState = nil
		c.activePlaybackStatus = nil
		c.activePlaybackInfo = nil
	}

	if c.session.PlaybackID != "" && key.PlaybackID != "" && c.session.PlaybackID != key.PlaybackID {
		return nil, nil, nil, false
	}

	if c.session.PlaybackID == "" && key.PlaybackID != "" {
		c.session.PlaybackID = key.PlaybackID
	}

	// Update cached state/status
	switch event := ev.(type) {
	case *player.PlaybackLoadedEvent:
		c.populatePluginFields(&event.State)
		c.activePlaybackState = &event.State
		c.activePlaybackInfo = event.State.PlaybackInfo
	case *player.LoadedMetadataEvent:
		c.activePlaybackStatus = playbackStatusFromEvent(event.BaseEvent, event.CurrentTime, event.Duration, event.Paused)
	case *player.CanPlayEvent:
		c.activePlaybackStatus = playbackStatusFromEvent(event.BaseEvent, event.CurrentTime, event.Duration, event.Paused)
	case *player.PausedEvent:
		c.activePlaybackStatus = playbackStatusFromEvent(event.BaseEvent, event.CurrentTime, event.Duration, true)
	case *player.ResumedEvent:
		c.activePlaybackStatus = playbackStatusFromEvent(event.BaseEvent, event.CurrentTime, event.Duration, false)
	case *player.StatusEvent:
		c.activePlaybackStatus = playbackStatusFromEvent(event.BaseEvent, event.CurrentTime, event.Duration, event.Paused)
	case *player.SeekedEvent:
		c.activePlaybackStatus = playbackStatusFromEvent(event.BaseEvent, event.CurrentTime, event.Duration, event.Paused)
	case *player.CompletedEvent:
		paused := false
		if c.activePlaybackStatus != nil {
			paused = c.activePlaybackStatus.Paused
		}
		c.activePlaybackStatus = playbackStatusFromEvent(event.BaseEvent, event.CurrentTime, event.Duration, paused)
		// devnote: snapshot the state, a TerminatedEvent can clear it before the update below runs.
		// KeepProgress: the user unmarked the episode during this playback, no progress update.
		if c.activePlaybackState != nil && !event.KeepProgress {
			completedState = new(*c.activePlaybackState)
		}
	case *player.TerminatedEvent:
		if c.activePlaybackState != nil {
			finalState = new(*c.activePlaybackState)
		}
		if c.activePlaybackStatus != nil {
			finalStatus = new(*c.activePlaybackStatus)
		}
		c.activePlaybackState = nil
		c.activePlaybackStatus = nil
		c.activePlaybackInfo = nil
		c.session = player.SessionKey{}
	}
	return finalState, finalStatus, completedState, true
}

func (c *Coordinator) handleBackendEvent(ev player.Event) {
	finalState, finalStatus, completedState, ok := c.applyBackendEvent(ev)
	if !ok {
		return
	}

	if finalState != nil && finalStatus != nil && c.ctx.Err() == nil {
		c.updateContinuityState(*finalState, finalStatus.CurrentTime, finalStatus.Duration)
	}

	if completedState != nil {
		state := *completedState
		c.goTracked("progress update", func() { c.updateProgressOnCompletion(state) })
	}

	select {
	case c.eventBus <- ev:
	default:
		c.logger.Warn().Msg("mediacore: coordinator event bus full")
	}
}

func (c *Coordinator) SetupSharedEffects() {
	c.effectsOnce.Do(func() {
		sub := c.subscribe("coordinator:effects")
		c.goTracked("shared effects", func() {
			for {
				var event player.Event
				select {
				case <-c.ctx.Done():
					return
				case ev, ok := <-sub.Events():
					if !ok || c.ctx.Err() != nil {
						return
					}
					event = ev
				}
				// The watch history write (and the trim after it) runs here: Shutdown waits for it.
				safely("shared effects", func() { c.sharedEffect(event) })
			}
		})
	})
}

// sharedEffect writes the watch history for one event (SetupSharedEffects).
func (c *Coordinator) sharedEffect(event player.Event) {
	switch value := event.(type) {
	case *player.PausedEvent:
		c.updateContinuity(value.CurrentTime, value.Duration)
	case *player.StatusEvent:
		state, ok := c.GetActivePlaybackState()
		if !ok || state.PlaybackInfo.Media == nil || state.PlaybackInfo.Episode == nil {
			return
		}
		c.updateContinuityState(state, value.CurrentTime, value.Duration)
	case *player.SeekedEvent:
		c.updateContinuity(value.CurrentTime, value.Duration)
	}
}

// updateProgressOnCompletion updates the entry progress once the episode has been watched.
// It takes the state the CompletedEvent belonged to, the session may already be gone.
func (c *Coordinator) updateProgressOnCompletion(state player.PlaybackState) {
	if state.PlaybackInfo == nil || state.PlaybackInfo.Media == nil || state.PlaybackInfo.Episode == nil || c.platformRef == nil {
		return
	}

	c.settingsMu.RLock()
	shouldUpdate := c.settings != nil && c.settings.GetLibrary().AutoUpdateProgress
	c.settingsMu.RUnlock()
	if !shouldUpdate {
		return
	}

	mediaID := state.PlaybackInfo.Media.GetID()
	progress := state.PlaybackInfo.Episode.GetProgressNumber()
	total := state.PlaybackInfo.Media.Episodes

	collection, err := c.platformRef.Get().GetAnimeCollection(c.ctx, false)
	if err == nil {
		if listEntry, hasEntry := collection.GetListEntryFromAnimeId(mediaID); hasEntry {
			if listEntry.Progress != nil && progress <= *listEntry.Progress {
				return
			}
		}
	}

	c.logger.Debug().Int("mediaId", mediaID).Int("progress", progress).Msg("mediacore: Updating entry progress")

	if c.ctx.Err() != nil {
		return
	}
	err = c.platformRef.Get().UpdateEntryProgress(c.ctx, mediaID, progress, total)
	if err == nil && c.refreshAnimeCollectionFunc != nil {
		c.refreshAnimeCollectionFunc()
	} else if err != nil {
		c.logger.Error().Err(err).Msgf("mediacore: Failed to update progress for media %d", mediaID)
	}
}

func playbackStatusFromEvent(base player.BaseEvent, currentTime, duration float64, paused bool) *player.PlaybackStatus {
	return &player.PlaybackStatus{
		ID:          base.Session.PlaybackID,
		ClientID:    base.Session.ClientID,
		Paused:      paused,
		CurrentTime: currentTime,
		Duration:    duration,
	}
}

func (c *Coordinator) restoreContinuity(info *player.PlaybackInfo) {
	if c.continuityManager == nil || info.InitialState != nil || info.Media == nil || info.Episode == nil || info.IsNakamaWatchParty {
		return
	}
	if info.DisableRestoreFromContinuity != nil && *info.DisableRestoreFromContinuity {
		return
	}

	settings := c.continuityManager.GetSettings()
	if settings == nil || !settings.WatchContinuityEnabled {
		return
	}

	history := c.continuityManager.GetExternalPlayerEpisodeWatchHistoryItem(
		info.StreamPath,
		true,
		info.Episode.GetEpisodeNumber(),
		info.Media.GetID(),
	)
	if history == nil || !history.Found || history.Item == nil || history.Item.CurrentTime <= 0 {
		return
	}

	info.InitialState = &player.InitialState{CurrentTime: new(history.Item.CurrentTime)}
}

func (c *Coordinator) updateContinuity(currentTime, duration float64) {
	state, ok := c.GetActivePlaybackState()
	if !ok {
		return
	}
	c.updateContinuityState(state, currentTime, duration)
}

func (c *Coordinator) updateContinuityState(state player.PlaybackState, currentTime, duration float64) {
	if c.continuityManager == nil || state.PlaybackInfo == nil || state.PlaybackInfo.Media == nil || state.PlaybackInfo.Episode == nil || duration <= 0 {
		return
	}
	settings := c.continuityManager.GetSettings()
	if settings == nil || !settings.WatchContinuityEnabled {
		return
	}

	kind := continuity.MediastreamKind
	if state.PlaybackInfo.PlaybackType == player.PlaybackTypeOnlinestream {
		kind = continuity.OnlinestreamKind
	}
	_ = c.continuityManager.UpdateWatchHistoryItem(&continuity.UpdateWatchHistoryItemOptions{
		CurrentTime:   currentTime,
		Duration:      duration,
		MediaId:       state.PlaybackInfo.Media.GetID(),
		EpisodeNumber: state.PlaybackInfo.Episode.GetEpisodeNumber(),
		Kind:          kind,
	})
}

func (c *Coordinator) populatePluginInfoFields(info *player.PlaybackInfo) {
	if info == nil {
		return
	}

	uri := info.PlaybackURI
	if uri == "" {
		uri = info.StreamURL
	}
	if uri != "" {
		if len(uri) > 5 && uri[len(uri)-5:] == ".m3u8" {
			info.StreamType = "hls"
		} else {
			info.StreamType = "native"
		}
	} else {
		info.StreamType = "unknown"
	}

	if info.LibassFonts == nil {
		info.LibassFonts = make([]*player.LibassFont, 0)
	}

	trueVal := true
	if len(info.SubtitleTracks) > 0 {
		tracks := make([]*player.SubtitleTrack, len(info.SubtitleTracks))
		for i, t := range info.SubtitleTracks {
			if t == nil {
				continue
			}
			trackCopy := *t
			if trackCopy.Src == nil {
				if trackCopy.URI != nil {
					trackCopy.Src = trackCopy.URI
				} else if trackCopy.SourceURL != nil {
					trackCopy.Src = trackCopy.SourceURL
				}
			}
			if trackCopy.Type == nil {
				trackCopy.Type = trackCopy.Format
			}
			if trackCopy.UseLibassRenderer == nil {
				trackCopy.UseLibassRenderer = &trueVal
			}
			tracks[i] = &trackCopy
		}
		info.SubtitleTracks = tracks
	}
}

func (c *Coordinator) populatePluginFields(state *player.PlaybackState) {
	if state == nil {
		return
	}

	if state.PlaybackInfo != nil {
		switch state.PlaybackInfo.Renderer {
		case player.RendererWeb:
			state.PlayerType = "web"
		case player.RendererNative:
			state.PlayerType = "native"
		case player.RendererMpv:
			state.PlayerType = "mpv"
		default:
			state.PlayerType = string(state.PlaybackInfo.Renderer)
		}

		c.populatePluginInfoFields(state.PlaybackInfo)
	}
}
