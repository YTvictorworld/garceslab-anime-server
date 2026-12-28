package playlist

import (
	"context"
	"encoding/json"
	"seanime/internal/events"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/platform"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/player"
	"seanime/internal/releases/localfile"
	"seanime/internal/shared/parking"
	"seanime/internal/torrentstream"
	"seanime/internal/util"
	"sync"
	"sync/atomic"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
)

type PlaylistClientEventType string

type ClientEvent struct {
	Type    PlaylistClientEventType `json:"type"`
	Payload interface{}             `json:"payload"`
}

const (
	ClientEventCurrentPlaylist PlaylistClientEventType = "current-playlist"
	ClientEventStart           PlaylistClientEventType = "start-playlist"
	ClientEventStop            PlaylistClientEventType = "stop-playlist"
	ClientEventPlayEpisode     PlaylistClientEventType = "play-episode"
	ClientEventReopenEpisode   PlaylistClientEventType = "reopen-episode"
)

type ClientPlaybackMethod string

const (
	ClientPlaybackMethodNone               ClientPlaybackMethod = ""
	ClientPlaybackMethodDefault            ClientPlaybackMethod = "default" // desktop media player
	ClientPlaybackMethodTranscode          ClientPlaybackMethod = "transcode"
	ClientPlaybackMethodExternalPlayerLink ClientPlaybackMethod = "externalPlayerLink"
	ClientPlaybackMethodNativePlayer       ClientPlaybackMethod = "nativePlayer"
)

func (m ClientPlaybackMethod) String() string {
	return string(m)
}

//--------------------------------------------------------------------------------------------------------------------------------------------------//

type PlaylistServerEventType string

type ServerEvent struct {
	Type    PlaylistServerEventType `json:"type"`
	Payload interface{}             `json:"payload"`
}

const (
	ServerEventCurrentPlaylist PlaylistServerEventType = "current-playlist"
	ServerEventPlayEpisode     PlaylistServerEventType = "play-episode"
	ServerEventPlayingEpisode  PlaylistServerEventType = "playing-episode"
)

//--------------------------------------------------------------------------------------------------------------------------------------------------//

type State string

const (
	StateIdle      State = "idle"
	StateStarted   State = "started"
	StateCompleted State = "completed"
	StateErrored   State = "errored"
	StateStopped   State = "stopped"
)

// desktopMediaPlayersFeature is the name in the error of a playlist that plays local files in the
// desktop media player: it is parked (internal/parked/mediaplayers).
const desktopMediaPlayersFeature = "Desktop media players"

// nakamaFeature is the name in the error of a playlist episode from a Nakama host's library:
// Nakama is parked (internal/parked/nakama).
const nakamaFeature = "Nakama"

const (
	SystemPlayer       = "system"
	NativePlayer       = "native"
	ExternalPlayerLink = "externalPlayerLink"
	Transcode          = "transcode"
)

//--------------------------------------------------------------------------------------------------------------------------------------------------//

type playlistData struct {
	playlist *anime.Playlist
	options  *startPlaylistPayload
}

type (
	Manager struct {
		// stateMu guards clientId, currentPlaylistData, currentEpisode, episodeGen, ctx and cancel. They
		// are read and written by the client event listener, the playlist goroutine and the public
		// methods at the same time, so they are only accessed through the small getters/setters below,
		// which never hold the lock while calling out. (mu still serializes whole operations, as before.)
		stateMu sync.RWMutex

		// Playlist being played currently
		clientId            string
		currentPlaylistData mo.Option[*playlistData]
		currentEpisode      mo.Option[*anime.PlaylistEpisode]
		// episodeGen numbers each time an episode is made current (also the same one again), for
		// every playlist of the manager; 0 is never used. A player session is tied to the number of
		// the episode it plays, so its late "completed" or "ended" can't act on a later one (#314).
		episodeGen uint64

		currentPlaybackMethod ClientPlaybackMethod
		playlists             anime.PlaylistStore
		platformRef           *util.Ref[platform.Platform]
		wsEventManager        events.WSEventManagerInterface

		directstreamManager     player.DirectStreams
		mediacoreCoordinator    player.Coordinator
		torrentstreamRepository *torrentstream.Repository
		debridClientRepository  playback.DebridClient

		mu     sync.Mutex
		logger *zerolog.Logger

		isStartingPlaylist atomic.Bool

		currentPlaybackCtx    context.Context
		currentPlaybackCancel func()

		state      atomic.Value
		playerType atomic.Value

		ctx    context.Context
		cancel context.CancelFunc

		// beforePanicStop runs when a recovered panic is about to stop a playlist, before the check
		// that it is still the current one (a seam for tests, set before the playlist starts; nil in
		// production).
		beforePanicStop func()
		// pauseAt, when set by a test before the playlist starts, is called by a playlist's
		// goroutines at the steps below, with the playlist they belong to (a seam for tests that
		// hold a goroutine there; nil in production).
		pauseAt func(step pauseStep, playlist *anime.Playlist)
	}

	NewManagerOptions struct {
		DirectStreamManager     player.DirectStreams
		TorrentstreamRepository *torrentstream.Repository
		DebridClientRepository  playback.DebridClient
		MediacoreCoordinator    player.Coordinator
		Logger                  *zerolog.Logger
		PlatformRef             *util.Ref[platform.Platform]
		WSEventManager          events.WSEventManagerInterface
		// Playlists saves the playlists (the library module's queries, refactor step S-17d).
		Playlists anime.PlaylistStore
	}
)

// pauseStep is a point of a playlist's goroutines where a test can hold them (Manager.pauseAt).
type pauseStep string

const (
	pauseBeforeFirstEpisode pauseStep = "before first episode" // the start is about to play its first episode
	pauseStartDone          pauseStep = "start done"           // the start's goroutine ends
	pauseBeforePlayerStop   pauseStep = "before player stop"   // a player event is about to stop the playlist
	pauseBeforeCleanup      pauseStep = "before cleanup"       // the playlist's context ended, before its cleanup
	pauseListenerDone       pauseStep = "listener done"        // the goroutine of the player events ends
)

func (m *Manager) pause(step pauseStep, playlist *anime.Playlist) {
	if m.pauseAt != nil {
		m.pauseAt(step, playlist)
	}
}

func NewManager(opts *NewManagerOptions) *Manager {
	ret := &Manager{
		directstreamManager:     opts.DirectStreamManager,
		logger:                  opts.Logger,
		torrentstreamRepository: opts.TorrentstreamRepository,
		debridClientRepository:  opts.DebridClientRepository,
		mediacoreCoordinator:    opts.MediacoreCoordinator,
		platformRef:             opts.PlatformRef,
		playlists:               opts.Playlists,
		wsEventManager:          opts.WSEventManager,
	}

	ret.listenToEvents()

	return ret
}

// playlistStore returns the playlist queries, or false (with a log line) when the app was built
// without them (mobile/ passes no core.ConfigOptions.NewPlaylists). The callers run in
// goroutines without a recover, so a nil store must never be called.
func (m *Manager) playlistStore(action string) (anime.PlaylistStore, bool) {
	if m.playlists == nil {
		m.logger.Warn().Str("action", action).Msg("playlist: Playlists are not available in this build, ignoring")
		return nil, false
	}
	return m.playlists, true
}

func (m *Manager) getClientId() string {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	return m.clientId
}

func (m *Manager) setClientId(clientId string) {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()
	m.clientId = clientId
}

func (m *Manager) getPlaylistData() (*playlistData, bool) {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	return m.currentPlaylistData.Get()
}

func (m *Manager) getCurrentEpisode() (*anime.PlaylistEpisode, bool) {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	return m.currentEpisode.Get()
}

// getCurrentEpisodeGen returns the current episode and its number (see episodeGen); 0 when no
// episode is current.
func (m *Manager) getCurrentEpisodeGen() (*anime.PlaylistEpisode, uint64) {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	episode, ok := m.currentEpisode.Get()
	if !ok {
		return nil, 0
	}
	return episode, m.episodeGen
}

func (m *Manager) setCurrentEpisode(episode *anime.PlaylistEpisode) {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()
	m.currentEpisode = mo.Some(episode)
	m.episodeGen++
}

// isCurrentPlaylist reports whether ctx is the context of the current playlist, not stopped: the
// goroutines of a playlist check it before they act, so a playlist that was replaced or stopped
// never acts on the one current now (#310).
func (m *Manager) isCurrentPlaylist(ctx context.Context) bool {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	return m.isCurrentPlaylistLocked(ctx)
}

// isCurrentPlaylistLocked is isCurrentPlaylist with stateMu held.
func (m *Manager) isCurrentPlaylistLocked(ctx context.Context) bool {
	return m.ctx == ctx && ctx.Err() == nil
}

// setStateIfCurrent stores the playback state for the playlist whose context is ctx, only if it is
// still the current one. Checked under stateMu, which a new playlist resets the state under, so a
// replaced playlist's late write can't land after the reset (#310).
func (m *Manager) setStateIfCurrent(ctx context.Context, state State) bool {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	if !m.isCurrentPlaylistLocked(ctx) {
		return false
	}
	m.state.Store(state)
	return true
}

// cancelCurrentPlaylist cancels the context of the running playlist goroutine, if any.
func (m *Manager) cancelCurrentPlaylist() {
	m.stateMu.RLock()
	cancel := m.cancel
	m.stateMu.RUnlock()
	if cancel != nil {
		cancel()
	}
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

type (
	startPlaylistPayload struct {
		DbId                    uint                 `json:"dbId"`
		LocalFilePlaybackMethod ClientPlaybackMethod `json:"localFilePlaybackMethod"`
		StreamPlaybackMethod    ClientPlaybackMethod `json:"streamPlaybackMethod"`
		ClientId                string               `json:"clientId"`
	}

	episodeRequestedPayload struct {
		Which              string `json:"which"`              // "next", "previous", or index
		IsCurrentCompleted bool   `json:"isCurrentCompleted"` // Whether to mark the current episode as completed
	}
)

func (m *Manager) sendCurrentPlaylistToClient() {
	playlistEpisode, _ := m.getCurrentEpisode()
	clientId := m.getClientId()

	data, ok := m.getPlaylistData()
	if !ok {
		m.wsEventManager.SendEventTo(clientId, string(events.PlaylistEvent), ServerEvent{
			Type: ServerEventCurrentPlaylist,
			Payload: struct {
				PlaylistEpisode *anime.PlaylistEpisode `json:"playlistEpisode"`
				Playlist        *anime.Playlist        `json:"playlist"`
			}{
				PlaylistEpisode: playlistEpisode,
				Playlist:        nil,
			},
		})
		return
	}
	m.wsEventManager.SendEventTo(clientId, string(events.PlaylistEvent), ServerEvent{
		Type: ServerEventCurrentPlaylist,
		Payload: struct {
			PlaylistEpisode *anime.PlaylistEpisode `json:"playlistEpisode"`
			Playlist        *anime.Playlist        `json:"playlist"`
		}{
			PlaylistEpisode: playlistEpisode,
			Playlist:        data.playlist,
		},
	})
}

func (m *Manager) listenToEvents() {
	go func() {
		subscriber := m.wsEventManager.SubscribeToClientPlaylistEvents("playlist-manager")

		for clientEvent := range subscriber.Channel {
			m.handleClientEvent(clientEvent)
		}
	}()
}

// panicMessage is what the user is told when a playlist stops on an unexpected error.
const panicMessage = "An unexpected error stopped the playlist, please report it"

// failPlaylist stops the current playlist after a recovered panic, with an error toast.
func (m *Manager) failPlaylist() {
	m.StopPlaylist(panicMessage, true)
}

// failPlaylistIfCurrent stops the playlist after a recovered panic only if isCurrent (called under
// stateMu) says it is still the current one. m.mu is held from the check to the stop: a playlist
// starts only under m.mu, so a newer one can't start in between and be stopped instead.
func (m *Manager) failPlaylistIfCurrent(isCurrent func() bool) {
	if m.beforePanicStop != nil {
		m.beforePanicStop()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stateMu.RLock()
	current := isCurrent()
	m.stateMu.RUnlock()
	if current {
		m.failPlaylist()
	}
}

// handleClientEvent handles one playlist event of the client. A panic is logged and the loop goes
// on with the next event; a start it interrupted no longer counts as in progress.
func (m *Manager) handleClientEvent(clientEvent *events.WebsocketClientEvent) {
	defer util.HandlePanicInModuleThen("playlist/handleClientEvent", func() {
		m.isStartingPlaylist.Store(false)
	})
	marshaledPayload, err := json.Marshal(clientEvent.Payload)
	if err != nil {
		return
	}
	event := ClientEvent{}
	err = json.Unmarshal(marshaledPayload, &event)
	if err != nil {
		return
	}
	switch event.Type {
	case ClientEventCurrentPlaylist:
		// UI requested current playlist
		m.sendCurrentPlaylistToClient()
	case ClientEventStart:
		// User is starting a new playlist
		m.logger.Debug().Msg("playlist: New playlist requested")

		if m.isStartingPlaylist.Load() {
			return
		}
		m.isStartingPlaylist.Store(true)

		// cancel any existing playback
		m.cancelCurrentPlaylist()
		payload := startPlaylistPayload{}
		if err := event.UnmarshalAs(&payload); err == nil {
			// Get the playlist
			m.setClientId(payload.ClientId)
			store, ok := m.playlistStore("start")
			if !ok {
				m.wsEventManager.SendEventTo(payload.ClientId, events.ErrorToast, anime.ErrPlaylistsUnavailable.Error())
				m.isStartingPlaylist.Store(false)
				return
			}
			playlist, err := store.GetPlaylist(payload.DbId)
			if err != nil {
				m.logger.Error().Err(err).Msg("playlist: failed to get playlist")
				m.wsEventManager.SendEventTo(payload.ClientId, events.ErrorToast, "Failed to retrieve playlist info")
				m.isStartingPlaylist.Store(false)
				return
			}
			// Start playlist
			go m.startPlaylistInBackground(playlist, &payload)
		}
		m.isStartingPlaylist.Store(false)
	case ClientEventStop:
		m.logger.Debug().Msg("playlist: Stop requested")
		m.StopPlaylist("Playlist stopped")
	case ClientEventPlayEpisode:
		payload := episodeRequestedPayload{}
		if err := event.UnmarshalAs(&payload); err == nil {
			m.PlayEpisode(payload.Which, payload.IsCurrentCompleted)
		}
	case ClientEventReopenEpisode:
		m.ReopenEpisode()
	default:
		m.logger.Error().Msgf("playlist: Unknown event type: %s", event.Type)
	}
}

// startPlaylistInBackground is startPlaylist for the goroutine a playlist starts on: a panic stops
// the playlist with an error toast instead of taking the server down.
func (m *Manager) startPlaylistInBackground(playlist *anime.Playlist, options *startPlaylistPayload) {
	defer util.HandlePanicInModuleThen("playlist/startPlaylist", func() {
		m.failPlaylistIfCurrent(func() bool {
			data, ok := m.currentPlaylistData.Get()
			return ok && data.playlist == playlist
		})
	})
	m.startPlaylist(playlist, options)
}

func (m *Manager) startPlaylist(playlist *anime.Playlist, options *startPlaylistPayload) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.cancelCurrentPlaylist()

	m.logger.Debug().Uint("dbId", playlist.DbId).Msg("playlist: Starting playlist")

	// store the playlist and create a new context; the goroutine below keeps its own copy of ctx so it
	// never waits on the context of a newer playlist
	ctx, cancel := context.WithCancel(context.Background())
	m.stateMu.Lock()
	m.currentPlaylistData = mo.Some(&playlistData{
		playlist: playlist,
		options:  options,
	})
	// A new playlist starts from no current episode: the previous playlist's goroutine no longer
	// resets them once it was replaced (they are this playlist's from now on), and an episode left
	// from it would make this playlist look for the episode after one it doesn't have.
	m.currentEpisode = mo.None[*anime.PlaylistEpisode]()
	m.ctx, m.cancel = ctx, cancel
	m.state.Store(StateIdle) // under stateMu: see setStateIfCurrent
	m.stateMu.Unlock()

	m.sendCurrentPlaylistToClient()

	var mediacoreSubscriber player.Subscriber
	if m.mediacoreCoordinator != nil {
		mediacoreSubscriber = m.mediacoreCoordinator.Subscribe("playlist-manager")
	}

	// failThisPlaylist stops this playlist after a recovered panic (not a newer one started since:
	// the check that it is still current and the stop are one step under m.mu).
	failThisPlaylist := func() {
		// Not once it was stopped either: a late panic must not toast or stop it again.
		m.failPlaylistIfCurrent(func() bool { return m.isCurrentPlaylistLocked(ctx) })
	}

	// continue in goroutine
	go func() {
		defer m.pause(pauseListenerDone, playlist)
		// watching is the player session that plays the current episode: the session of the last
		// "loaded metadata", tied to the number of the episode current then (see episodeGen).
		// Garceslab Anime (#314): "completed", "ended" and "terminated" used to act on whatever
		// episode was current when they arrived, so the late end of an episode the user had already
		// left (with "next") marked the next one as watched and skipped it. Now an event of another
		// session, or of a session whose episode is no longer current, is ignored.
		var watching struct {
			session   player.SessionKey
			gen       uint64
			completed bool
			// keepProgress: the completion asked not to update the list progress (Garceslab
			// Anime #386: the user marked the episode unwatched in the web player).
			keepProgress bool
		}
		// isWatched reports whether ev comes from the session that plays the current episode (or,
		// while the playlist starts and no episode is current yet, from the session loaded then).
		isWatched := func(ev player.Event) bool {
			if ev.GetSessionKey() != watching.session {
				return false
			}
			_, gen := m.getCurrentEpisodeGen()
			return gen == watching.gen
		}
		ignoreStale := func(ev player.Event) bool {
			if isWatched(ev) {
				return false
			}
			m.logger.Debug().Str("playbackId", ev.GetSessionKey().PlaybackID).Msgf("playlist: Ignoring %T of a player session whose episode is no longer current", ev)
			return true
		}

		playerEvents := mediacoreSubscriber.Events()
		for {
			select {
			case <-ctx.Done():
				m.logger.Trace().Uint("dbId", playlist.DbId).Msg("playlist: Current playlist context done")
				m.pause(pauseBeforeCleanup, playlist)
				// Replaced by a newer playlist (its own context is the current one): its state and its
				// subscription (same id) are the newer one's, leave them alone. Checked and reset
				// under m.mu, which a playlist starts under, so a newer one can't start in between.
				m.mu.Lock()
				defer m.mu.Unlock()
				m.stateMu.RLock()
				replaced := m.ctx != ctx
				m.stateMu.RUnlock()
				if replaced {
					return
				}
				m.resetPlaylist()
				if m.mediacoreCoordinator != nil {
					m.mediacoreCoordinator.Unsubscribe("playlist-manager")
				}
				return
			case event, open := <-playerEvents:
				// Garceslab Anime (#342): the media core closes its subscribers when it shuts down.
				// A receive on a closed channel returns at once, so the loop spun at full speed on
				// it. Stop this playlist (the next turn takes ctx.Done and cleans up) and stop
				// listening to the closed channel (a nil channel never receives).
				if !open {
					playerEvents = nil
					m.stopPlaylistIfCurrent(ctx, "Media core closed")
					continue
				}
				// Garceslab Anime (#310): once this playlist was replaced (or stopped), its queued
				// player events are no longer its own: the next turn takes ctx.Done and cleans up.
				if ctx.Err() != nil {
					continue
				}
				// Every event comes from the video core, the media core's only backend (the
				// desktop mpv core is parked), so the player is always the native one.
				playerType := NativePlayer

				// A panic on an event stops the playlist (with an error toast): its context ends,
				// so this loop resets it and returns on the next turn.
				func() {
					defer util.HandlePanicInModuleThen("playlist/playerEvent", failThisPlaylist)

					switch event.(type) {
					case *player.LoadedMetadataEvent:
						// This session now plays the current episode (none while the playlist starts).
						_, gen := m.getCurrentEpisodeGen()
						watching.session, watching.gen, watching.completed = event.GetSessionKey(), gen, false
						watching.keepProgress = false
						if m.setStateIfCurrent(ctx, StateStarted) {
							m.playerType.Store(playerType)
						}

					case *player.CompletedEvent:
						if m.playerType.Load() != playerType || ignoreStale(event) {
							return
						}
						watching.completed = true
						watching.keepProgress = event.(*player.CompletedEvent).KeepProgress
						m.markCompletedIfCurrent(watching.gen, watching.keepProgress)
						m.setStateIfCurrent(ctx, StateCompleted)

					case *player.EndedEvent:
						if m.playerType.Load() != playerType || ignoreStale(event) {
							return
						}
						// Only an episode that is playing can end: with none current when its session
						// loaded (the playlist was still starting) there is nothing to move on from.
						if watching.completed && watching.gen != 0 {
							m.markCompletedIfCurrent(watching.gen, watching.keepProgress)
							m.playNextEpisodeAfter(watching.gen)
						}
						m.setStateIfCurrent(ctx, StateIdle)

					case *player.TerminatedEvent:
						if m.playerType.Load() != playerType || ignoreStale(event) {
							return
						}
						if m.state.Load() == StateStarted || m.state.Load() == StateCompleted {
							m.pause(pauseBeforePlayerStop, playlist)
							m.stopPlaylistIfCurrent(ctx, "Playlist stopped")
						}
					}
				}()
			}
		}
	}()

	// Continue playlist
	go func() {
		defer m.pause(pauseStartDone, playlist)
		defer util.HandlePanicInModuleThen("playlist/playNextEpisodeAfter", failThisPlaylist)
		m.pause(pauseBeforeFirstEpisode, playlist)
		m.playFirstEpisode(ctx)
	}()

}

type (
	playEpisodePayload struct {
		PlaylistEpisode *anime.PlaylistEpisode `json:"playlistEpisode"`
	}
)

// playNextEpisodeAfter plays the episode after the one the player just finished, endedGen being
// the number it had when it was made current (see episodeGen); with endedGen 0 (the playlist
// starting), the one after the current episode, or the first one not watched yet.
//
// Garceslab Anime (#304): it used to return at once while another call was still loading an
// episode (an isLoadingNextEpisode flag), so an episode that ended while the previous load was
// still finishing never moved on to the next one. Now it waits for that load (m.mu), and only skips
// when the playlist has already moved past the episode that ended, so the same ending never
// advances twice. #314: that episode is told by its number, not by the episode itself, so an end
// of an earlier play of the same episode (reopened since) doesn't count either.
func (m *Manager) playNextEpisodeAfter(endedGen uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.playNextEpisodeAfterLocked(endedGen)
}

// playFirstEpisode is the start of the playlist whose context is ctx: it plays the first episode
// not watched yet, only if that playlist is still the current one.
//
// Garceslab Anime (#310): the start runs on its own goroutine and waits for m.mu. When a newer
// playlist started first, it played "the next episode" of the newer playlist (the one after its
// first), so the newer playlist skipped its first episode.
func (m *Manager) playFirstEpisode(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.isCurrentPlaylist(ctx) {
		m.logger.Debug().Msg("playlist: The playlist was replaced or stopped before its first episode")
		return
	}
	m.playNextEpisodeAfterLocked(0)
}

// stopPlaylistIfCurrent stops the playlist whose context is ctx, only if it is still the current
// one. m.mu is held from the check to the stop: a playlist starts only under m.mu, so a newer one
// can't start in between and be stopped instead (#310: a "terminated" of the old playlist's player
// stopped the playlist that had just replaced it).
func (m *Manager) stopPlaylistIfCurrent(ctx context.Context, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.isCurrentPlaylist(ctx) {
		m.logger.Debug().Str("reason", reason).Msg("playlist: Not stopping, the playlist was already replaced or stopped")
		return
	}
	m.StopPlaylist(reason)
}

// playNextEpisodeAfterLocked is playNextEpisodeAfter with m.mu held.
func (m *Manager) playNextEpisodeAfterLocked(endedGen uint64) {
	if endedGen != 0 {
		if _, gen := m.getCurrentEpisodeGen(); gen != endedGen {
			m.logger.Debug().Msg("playlist: The playlist already moved past the episode that ended")
			return
		}
	}
	m.state.Store(StateIdle)

	m.logger.Trace().Msg("playlist: Playing next episode")

	m.wsEventManager.SendEventTo(m.getClientId(), string(events.PlaylistEvent), ServerEvent{
		Type:    ServerEventPlayingEpisode,
		Payload: nil,
	})

	data, ok := m.getPlaylistData()
	if !ok {
		m.logger.Error().Msg("playlist: Cannot play next episode, no playlist is currently playing")
		return
	}

	var episode *anime.PlaylistEpisode

	currentEpisode, found := m.getCurrentEpisode()

	if !found {
		// find episode
		for _, playlistEp := range data.playlist.Episodes {
			if playlistEp.IsCompleted {
				continue
			}
			episode = playlistEp
			break
		}
	} else {
		episode, _ = data.playlist.NextEpisode(currentEpisode)
	}

	if episode == nil {
		m.logger.Error().Msg("playlist: Cannot play next episode, no episodes in playlist")
		return
	}

	m.playEpisode(episode)
	// It used to append the next local file to the desktop media player (prepareNextEpisode),
	// which is parked (internal/parked/mediaplayers).
}

func (m *Manager) hasNextEpisode() bool {
	data, ok := m.getPlaylistData()
	if !ok {
		return false
	}

	var found bool
	for _, playlistEp := range data.playlist.Episodes {
		if playlistEp.IsCompleted {
			continue
		}
		found = true
		break
	}

	return found
}

func (m *Manager) markCurrentAsCompleted() {
	currentEpisode, ok := m.getCurrentEpisode()
	if !ok {
		return
	}
	m.markEpisodeCompleted(currentEpisode, false)
}

// markCompletedIfCurrent marks the current episode as completed only if gen is still its number
// (see episodeGen): a player session's "completed" counts for the episode it played, not for one
// the user moved on to since (#314).
func (m *Manager) markCompletedIfCurrent(gen uint64, keepProgress bool) {
	episode, currentGen := m.getCurrentEpisodeGen()
	if episode == nil || gen == 0 || currentGen != gen {
		return
	}
	m.markEpisodeCompleted(episode, keepProgress)
}

// markEpisodeCompleted marks the episode completed in the playlist (so it moves on) and updates
// the list progress, unless keepProgress (the user marked it unwatched during the playback).
func (m *Manager) markEpisodeCompleted(currentEpisode *anime.PlaylistEpisode, keepProgress bool) {
	m.logger.Trace().Msg("playlist: Marking current episode as completed")

	data, ok := m.getPlaylistData()
	if !ok {
		// (this used to call m.mu.Unlock(), unlocking a mutex the caller may not hold)
		return
	}

	if currentEpisode.IsCompleted {
		return
	}

	currentEpisode.IsCompleted = true

	_ = data
	go func(currentEpisode anime.PlaylistEpisode) {
		defer util.RecoverInModule("playlist/saveCompletedEpisode")
		// update the playlist in db
		if store, ok := m.playlistStore("update"); ok {
			if err := store.UpdatePlaylist(data.playlist); err != nil {
				m.logger.Error().Err(err).Msg("playlist: Failed to update playlist")
			}
		}
		if keepProgress {
			return
		}
		// update the progress
		err := m.platformRef.Get().UpdateEntryProgress(context.Background(), currentEpisode.Episode.BaseAnime.GetID(), currentEpisode.Episode.ProgressNumber, currentEpisode.Episode.BaseAnime.Episodes)
		if err != nil {
			m.logger.Error().Err(err).Msg("playlist: Failed to update progress")
		}
	}(*currentEpisode)

	m.sendCurrentPlaylistToClient()

	return
}

func (m *Manager) resetPlaylist() {
	m.stateMu.Lock()
	m.currentPlaylistData = mo.None[*playlistData]()
	m.currentEpisode = mo.None[*anime.PlaylistEpisode]()
	m.cancel = nil
	m.stateMu.Unlock()
	m.sendCurrentPlaylistToClient()
}

func (m *Manager) playEpisode(episode *anime.PlaylistEpisode) {
	data, ok := m.getPlaylistData()
	if !ok {
		return
	}

	m.logger.Trace().Int("mediaId", episode.Episode.BaseAnime.ID).Str("aniDBEpisode", episode.Episode.AniDBEpisode).Msg("playlist: Playing episode")

	m.state.Store(StateIdle)

	m.wsEventManager.SendEventTo(m.getClientId(), string(events.PlaylistEvent), ServerEvent{
		Type:    ServerEventPlayingEpisode,
		Payload: nil,
	})

	m.state.Store(StateIdle)

	// store pointer to episode
	m.setCurrentEpisode(episode)

	m.sendCurrentPlaylistToClient()

	// play the file
	// - if external player link, do nothing
	// - if nakama stream, launch it from client
	// - if local file & desktop player, launch it from server
	// - if torrent/debrid stream, launch it from client

	isLf := isLocalFile(episode)
	isNakama := episode.IsNakama
	isTorrentOrDebridStream := !isLf && !isNakama

	//// it's a local file and user uses an external player link, do nothing
	//if (isLf && data.options.LocalFilePlaybackMethod == ClientPlaybackMethodExternalPlayerLink) ||
	//	(isNakama && data.options.LocalFilePlaybackMethod == ClientPlaybackMethodExternalPlayerLink) ||
	//	(isTorrentOrDebridStream && data.options.StreamPlaybackMethod == ClientPlaybackMethodExternalPlayerLink) {
	//	m.logger.Trace().Msg("playlist: External player link, skipping playback")
	//
	//	m.currentPlaybackMethod = ClientPlaybackMethodExternalPlayerLink
	//
	//	return
	//}

	if (isLf && data.options.LocalFilePlaybackMethod != ClientPlaybackMethodNativePlayer) ||
		(isNakama && data.options.LocalFilePlaybackMethod != ClientPlaybackMethodNativePlayer) ||
		(isTorrentOrDebridStream && data.options.StreamPlaybackMethod != ClientPlaybackMethodNativePlayer) ||
		episode.WatchType == anime.WatchTypeOnline {
		if m.mediacoreCoordinator != nil {
			session, ok := m.mediacoreCoordinator.GetActiveSession()
			if ok {
				m.mediacoreCoordinator.Terminate(session)
			}
		}
	}

	// local file and desktop media player: the desktop media players are parked
	// (internal/parked/mediaplayers, issue #143), so the playlist stops with the parked error.
	if isLf && !isNakama && data.options.LocalFilePlaybackMethod == ClientPlaybackMethodDefault {
		err := parking.Error(desktopMediaPlayersFeature)
		m.logger.Debug().Err(err).Msg("playlist: Cannot play local file in a desktop media player")
		m.StopPlaylist(err.Error(), true)

		m.currentPlaybackMethod = ClientPlaybackMethodDefault

		return

	} else if isLf && !isNakama && data.options.LocalFilePlaybackMethod == ClientPlaybackMethodNativePlayer {
		// local file and native media player, play it from server
		m.logger.Debug().Msg("playlist: Local file and native media player, playing from server")
		err := m.directstreamManager.PlayLocalFile(context.Background(), player.PlayLocalFileOptions{
			ClientId:   "",
			Path:       episode.Episode.LocalFile.Path,
			LocalFiles: []*localfile.LocalFile{episode.Episode.LocalFile},
		})
		if err != nil {
			m.logger.Error().Err(err).Msg("playlist: Failed to start playing local file")
			m.StopPlaylist("Failed to start playing local file")
		}

		m.currentPlaybackMethod = ClientPlaybackMethodNativePlayer

		return
	}
	// An episode from a Nakama host's library: Nakama is parked (internal/parked/nakama, S-16c),
	// so the playlist stops with the parked error.
	if isNakama && (data.options.LocalFilePlaybackMethod == ClientPlaybackMethodDefault || data.options.LocalFilePlaybackMethod == ClientPlaybackMethodNativePlayer) {
		err := parking.Error(nakamaFeature)
		m.logger.Debug().Err(err).Msg("playlist: Cannot play an episode from a Nakama host")
		m.StopPlaylist(err.Error(), true)

		m.currentPlaybackMethod = ClientPlaybackMethodDefault

		return
	}

	m.logger.Trace().Msg("playlist: Sending play episode event to client")

	m.wsEventManager.SendEventTo(m.getClientId(), string(events.PlaylistEvent), ServerEvent{
		Type: ServerEventPlayEpisode,
		Payload: playEpisodePayload{
			PlaylistEpisode: episode,
		},
	})
}

// Target check methods removed as routing and filtering is handled by the Coordinator.

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (m *Manager) StopPlaylist(reason string, isError ...bool) {
	m.logger.Trace().Str("reason", reason).Msg("playlist: Stopping current playlist")
	m.cancelCurrentPlaylist()
	clientId := m.getClientId()
	data, ok := m.getPlaylistData()
	// Delete playlist if all episodes are completed
	go func(data *playlistData, ok bool) {
		defer util.RecoverInModule("playlist/deleteCompletedPlaylist")
		if !ok || data == nil {
			return
		}
		d := *data
		if len(d.playlist.Episodes) == 0 {
			return
		}
		var completedEpisodes int
		for _, episode := range d.playlist.Episodes {
			if episode.IsCompleted {
				completedEpisodes++
			}
		}
		if completedEpisodes == len(d.playlist.Episodes) {
			store, ok := m.playlistStore("delete")
			if !ok {
				return
			}
			_ = store.DeletePlaylist(d.playlist.DbId)
			m.wsEventManager.SendEventTo(clientId, events.InvalidateQueries, []string{events.GetPlaylistsEndpoint})
		}
	}(data, ok)
	m.isStartingPlaylist.Store(false)
	m.resetPlaylist()
	if len(isError) > 0 && isError[0] {
		m.wsEventManager.SendEventTo(clientId, events.ErrorToast, reason)
		return
	}
	m.wsEventManager.SendEventTo(clientId, events.InfoToast, reason)
}

// PlayEpisode plays the next episode in the playlist
// isEpisodeCompleted is true if the current episode is completed (used for manual tracking)
func (m *Manager) PlayEpisode(which string, isCurrentCompleted bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.logger.Debug().Str("which", which).Bool("isCurrentCompleted", isCurrentCompleted).Msg("playlist: Episode requested")

	if isCurrentCompleted {
		m.markCurrentAsCompleted()
	}

	data, ok := m.getPlaylistData()
	if !ok {
		return
	}

	currentEpisode, ok := m.getCurrentEpisode()
	if !ok {
		if which == "next" {
			m.logger.Debug().Msg("playlist: No episodes in playlist, playing next episode")
			for _, playlistEp := range data.playlist.Episodes {
				if playlistEp.IsCompleted {
					continue
				}
				m.playEpisode(playlistEp)
				break
			}
		}
		return
	}

	var episode *anime.PlaylistEpisode

	switch which {
	case "next":
		episode, _ = data.playlist.NextEpisode(currentEpisode)
	case "previous":
		episode, _ = data.playlist.PreviousEpisode(currentEpisode)
	}

	if episode == nil {
		m.logger.Error().Msgf("playlist: Episode not found for '%s'", which)
		return
	}

	m.logger.Debug().Str("which", which).Int("mediaId", episode.Episode.BaseAnime.ID).Str("aniDBEpisode", episode.Episode.AniDBEpisode).Str("episode", episode.Episode.DisplayTitle).Msg("playlist: Episode found")

	m.playEpisode(episode)
}

func (m *Manager) ReopenEpisode() {
	m.mu.Lock()
	defer m.mu.Unlock()

	_, ok := m.getPlaylistData()
	if !ok {
		return
	}

	currentEpisode, ok := m.getCurrentEpisode()
	if !ok {
		return
	}

	m.playEpisode(currentEpisode)
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (e *ClientEvent) UnmarshalAs(dest interface{}) error {
	marshaled, _ := json.Marshal(e.Payload)
	return json.Unmarshal(marshaled, dest)
}

func (m *Manager) isSameEpisode(a *anime.Episode, b *anime.Episode) bool {
	if a == nil || b == nil {
		return false
	}

	// If one file is a local file, use progress number for comparison
	if a.LocalFile != nil || b.LocalFile != nil {
		return a.BaseAnime.ID == b.BaseAnime.ID && a.ProgressNumber == b.ProgressNumber
	}

	// Otherwise, use AniDB episode number for comparison
	return a.BaseAnime.ID == b.BaseAnime.ID && a.AniDBEpisode == b.AniDBEpisode
}
