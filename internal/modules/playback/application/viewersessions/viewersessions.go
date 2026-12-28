// Package viewersessions is the playback side of the viewer sessions (Garceslab Anime phase 2,
// docs/features/phase2-direct-play.md): up to SEANIME_MAX_VIEWERS (3) devices play a debrid link
// directly at the same time, each in its own session (the profiles module's registry,
// contracts/sessions), while the relayed playbacks (web browser, torrent streams, library files,
// transcoding) keep the single playback lane of phase 1, which takes one of the slots too.
//
// It starts and cancels a debrid stream with its slot (was HandleDebridStartStream and
// HandleDebridCancelStream in internal/handlers) and connects the registry to the lane and to the
// debrid streams (was installViewerSessions and onViewerSessionEnded in internal/core/profiles.go).
// Refactor step S-15 (d) moved it here without changing what it does.
package viewersessions

import (
	"context"
	"errors"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	playback "seanime/internal/modules/playback/contracts"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

// Ports are what the viewer sessions need from outside the module. Each is read on every call:
// the registry and the lane exist only once the profiles runtime is installed.
type Ports struct {
	// Viewers returns the viewer sessions registry (nil without profiles).
	Viewers func() sessions.Registry
	// Lane returns the relayed playback lane (nil without profiles).
	Lane func() profiles.PlaybackLane
	// Streams returns the debrid stream start (nil: none).
	Streams func() playback.Streams
	// ResolveMagnet returns the magnet link of a release (the torrent search).
	ResolveMagnet func(t *hibiketorrent.AnimeTorrent) (string, error)
	Logger        *zerolog.Logger
	// EndRelayed ends the relayed playback of a client (its player's session on the media core),
	// if the relay plays that client's stream of that episode (mediaID, episode; 0: any), so a
	// newer start of the same device is never ended (nil: nothing to end). The media core lets
	// go of it asynchronously.
	EndRelayed func(clientID string, mediaID, episode int)
	// OnStopped hears that a device stopped watching: its viewer session ended (Garceslab
	// Anime: the subtitle translation stops counting it as a viewer; nil: nobody).
	OnStopped func(clientID string, profileID int64)
}

// Service starts and cancels the debrid streams with their viewing slot.
type Service struct {
	ports Ports

	// The registry's idle and disconnect checks: started once by Install, stopped by Close.
	checksMu      sync.Mutex
	checksStarted bool
	closed        bool
	stopChecks    context.CancelFunc
	checksDone    chan struct{}

	// claimer is the client whose browser start took the relayed lane to play directly (#100;
	// "" none): that client also holds a viewer session, which already counts as its slot.
	claimMu      sync.Mutex
	claimer      string
	claimProfile *profiles.Profile // the claimer's profile (nil: none)
	claimGen     uint64            // the lane's generation the claim took
}

// New builds the viewer sessions' playback side.
func New(ports Ports) *Service {
	return &Service{ports: ports}
}

func (s *Service) viewers() sessions.Registry {
	if s.ports.Viewers == nil {
		return nil
	}
	return s.ports.Viewers()
}

func (s *Service) lane() profiles.PlaybackLane {
	if s.ports.Lane == nil {
		return nil
	}
	return s.ports.Lane()
}

func (s *Service) streams() playback.Streams {
	if s.ports.Streams == nil {
		return nil
	}
	return s.ports.Streams()
}

// SlotError is a start refused for its viewing slot: the registry's LANES_FULL or missing client
// id, or the lane's PLAYBACK_BUSY. The route answers it with 409 or 400 (see webapi).
type SlotError struct{ Err error }

func (e *SlotError) Error() string { return e.Err.Error() }
func (e *SlotError) Unwrap() error { return e.Err }

// Start starts a debrid stream for the requesting client. A direct stream (the client plays the
// debrid link itself) takes a viewer session; a relayed one takes the playback lane and ends the
// client's direct session. device names the client for "Now watching". If the start fails, the
// direct session it took is released (that session only, by its id: #256); so is the relayed lane (#250), right away or when the start
// fails later, but only if this start took it while it was free and nobody took it since.
func (s *Service) Start(ctx context.Context, opts *playback.StartStreamOptions, device string) error {
	// A browser's start (#100) takes a viewer session too: a repackaged stream is its own session
	// on the server's converter, not the single relayed lane.
	direct := opts.PlaybackType.TakesViewerSession()
	releaseLane := func() {}
	sessionID := ""
	if direct {
		id, err := s.acquireDirectSession(ctx, opts.ClientId, opts.MediaId, opts.EpisodeNumber, device)
		if err != nil {
			return &SlotError{Err: err}
		}
		// #256: the stream is named after this session, so its failure or the session's end
		// touches only this start, never a newer one on the same device.
		sessionID = id
		ctx = playback.WithViewerSession(ctx, sessionID, s.sessionState(opts.ClientId, sessionID))
		if opts.PlaybackType == playback.PlaybackTypeBrowser {
			// #100: when the browser plays the file directly it goes through the server's relay,
			// which plays one stream at a time: it takes the relayed lane then, so a later start
			// through the relay (another device) is refused instead of replacing its stream.
			ctx = playback.WithRelayClaim(ctx, s.relayClaim(ctx, opts.ClientId))
		}
	} else {
		release, err := s.acquireRelayedLane(ctx, opts.ClientId)
		if err != nil {
			return &SlotError{Err: err}
		}
		releaseLane = s.laneReleaser(opts.ClientId, release)
		ctx = playback.WithStartFailedHook(ctx, releaseLane)
	}
	releaseOnError := func() {
		if !direct {
			releaseLane()
			return
		}
		// By id (#256): a newer start of the same episode on the same device took a new session,
		// which this failure must leave alone.
		if viewers := s.viewers(); viewers != nil && sessionID != "" {
			_, _ = viewers.ReleaseByID(sessionID, sessions.ReasonFailed)
		}
	}

	if opts.Torrent != nil {
		magnet, err := s.ports.ResolveMagnet(opts.Torrent)
		if err != nil {
			releaseOnError()
			return err
		}

		opts.Torrent.MagnetLink = magnet
	}

	// A newer start of the device replaced this one while it waited (the magnet link is an
	// extension call): stop without touching the newer start's session or stream (#256). If the
	// session ended for another reason instead, say so (#263): there is nothing left to release.
	// The stream start checks it again, atomically, when it takes the device's stream.
	if direct {
		if err := s.sessionState(opts.ClientId, sessionID)(); err != nil {
			return err
		}
	}

	if err := s.streams().StartStream(ctx, opts); err != nil {
		if errors.Is(err, playback.ErrStartSuperseded) || errors.Is(err, playback.ErrStartSessionEnded) {
			return err
		}
		releaseOnError()
		return err
	}
	return nil
}

// sessionState returns a check that the client's viewer session is still sessionID: nil if it is,
// ErrStartSuperseded if the device has another session (a newer start replaced it),
// ErrStartSessionEnded if it has none (the session ended for another reason while the start
// waited: idle, disconnected, stopped from Settings, the profile watching on another device or
// deleted; #263). Without viewer sessions it always says nil.
func (s *Service) sessionState(clientID, sessionID string) func() error {
	return func() error {
		viewers := s.viewers()
		if viewers == nil || sessionID == "" {
			return nil
		}
		cur, ok := viewers.Get(clientID)
		switch {
		case !ok:
			return playback.ErrStartSessionEnded
		case cur.ID != sessionID:
			return playback.ErrStartSuperseded
		}
		return nil
	}
}

// Cancel cancels the client's direct stream (and frees its viewing slot); without one, the
// relayed stream, as upstream.
func (s *Service) Cancel(clientID string, opts *playback.CancelStreamOptions) {
	s.streams().CancelStreamFor(clientID, opts)
	if viewers := s.viewers(); viewers != nil && clientID != "" {
		viewers.Release(clientID, 0, 0, sessions.ReasonStopped)
	}
}

// acquireDirectSession takes a viewing slot for a direct debrid stream of the requesting client
// and returns its session id. Without profiles (or viewer sessions) it does nothing ("").
func (s *Service) acquireDirectSession(ctx context.Context, clientID string, mediaID, episode int, device string) (string, error) {
	viewers := s.viewers()
	if viewers == nil {
		return "", nil
	}
	req := sessions.AcquireRequest{
		ClientID: clientID,
		MediaID:  mediaID,
		Episode:  episode,
		Device:   device,
	}
	if p := profiles.FromContext(ctx); p != nil {
		req.ProfileID, req.ProfileName = p.ID, p.Name
	}
	sess, err := viewers.Acquire(req)
	if err != nil {
		return "", err
	}
	return sess.ID, nil
}

// acquireRelayedLane takes the single relayed playback lane (phase 1) for the requesting client,
// and ends its direct session: the device now plays through the server instead. release frees the
// lane again if the start fails (nil without profiles; see PlaybackLane.AcquireForStart).
func (s *Service) acquireRelayedLane(ctx context.Context, clientID string) (release func() bool, err error) {
	lane := s.lane()
	if lane == nil {
		return nil, nil
	}
	release, err = lane.AcquireForStart(profiles.FromContext(ctx), clientID)
	if err != nil {
		return nil, err
	}
	s.setClaimer("") // a relayed start holds the lane now, not a browser's direct play
	if viewers := s.viewers(); viewers != nil && clientID != "" {
		viewers.Release(clientID, 0, 0, sessions.ReasonNewSession)
	}
	return release, nil
}

// relayClaim takes the relayed lane for a browser's start that plays directly, keeping its viewer
// session (the registry doesn't count the lane of a profile that has a session as another slot).
func (s *Service) relayClaim(ctx context.Context, clientID string) func() (func(), error) {
	return func() (func(), error) {
		lane := s.lane()
		if lane == nil {
			return func() {}, nil
		}
		release, gen, err := lane.AcquireForStartGen(profiles.FromContext(ctx), clientID)
		if err != nil {
			return nil, err
		}
		free := s.laneReleaser(clientID, release)
		s.claimMu.Lock()
		s.claimer, s.claimProfile, s.claimGen = clientID, profiles.FromContext(ctx), gen
		s.claimMu.Unlock()
		return func() {
			s.claimMu.Lock()
			if s.claimer == clientID {
				s.claimer, s.claimProfile = "", nil
			}
			s.claimMu.Unlock()
			free()
		}, nil
	}
}

func (s *Service) setClaimer(clientID string) {
	s.claimMu.Lock()
	s.claimer, s.claimProfile = clientID, nil
	s.claimMu.Unlock()
}

// endsPlayback reports whether a session that ended for reason stops its device's playback: the
// same profile on another device, Settings → Stop, the profile deleted, the browser gone (see
// below). The client starting another episode itself keeps it (its new start claims the lane
// again); a failed start has no playback.
func endsPlayback(reason sessions.Reason) bool {
	switch reason {
	case sessions.ReasonReplaced, sessions.ReasonAdmin, sessions.ReasonProfileGone,
		// A closed tab says nothing: its websocket gone for 45 s (a network blip is shorter) or no
		// request for the idle timeout (an open player keeps its session alive, also paused,
		// until it gives up on a forgotten tab) means the browser is gone, and its relayed
		// playback would otherwise keep the lane busy (third review of #376).
		sessions.ReasonDisconnected, sessions.ReasonIdle:
		return true
	}
	return false
}

// releaseWait bounds how long endClaim waits for the media core to let go of an ended playback
// before it frees the lane.
const releaseWait = 5 * time.Second

// endClaim runs when a viewer session ends: if its client is the browser holding the relayed lane
// to play directly and the reason stops its playback, that episode's relayed playback is ended
// and the lane freed once the media core has let go of it (test-server run: the lane stayed
// "relayed: <profile>" after the browser had gone and the session was stopped, and kept taking a
// slot).
func (s *Service) endClaim(vs sessions.ViewerSession, reason sessions.Reason) {
	if !endsPlayback(reason) || vs.ClientID == "" {
		return
	}
	s.claimMu.Lock()
	if s.claimer != vs.ClientID {
		s.claimMu.Unlock()
		return
	}
	p, gen := s.claimProfile, s.claimGen
	s.claimer, s.claimProfile = "", nil
	s.claimMu.Unlock()
	if s.ports.EndRelayed != nil {
		s.ports.EndRelayed(vs.ClientID, vs.MediaID, vs.Episode)
	}
	lane := s.lane()
	if lane == nil {
		return
	}
	go func() {
		// The media core ends its session asynchronously (its terminated event): the lane is
		// freed once nothing plays through the server any more.
		deadline := time.Now().Add(releaseWait)
		for {
			if lane.Generation() != gen {
				return // taken or renewed since (another start): not this claim's to free
			}
			if lane.ReleaseIfIdle(p, gen) {
				if s.ports.Logger != nil {
					s.ports.Logger.Debug().Str("clientId", vs.ClientID).Msg("profiles: The relayed playback lane is free again (its browser's session ended)")
				}
				return
			}
			if time.Now().After(deadline) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
}

// laneHeldByViewer reports whether the lane (owned by p) is held by a browser's direct play whose
// client still has its viewer session: only that exact device counts once. Another device of the
// same profile on the relay still takes a slot of its own.
func (s *Service) laneHeldByViewer(viewers sessions.Registry, p *profiles.Profile) bool {
	s.claimMu.Lock()
	claimer := s.claimer
	s.claimMu.Unlock()
	if claimer == "" || p == nil {
		return false
	}
	vs, ok := viewers.Get(claimer)
	return ok && vs.ProfileID == p.ID
}

// laneReleaser returns what a failed relayed start calls: it frees the lane the start took (once;
// the lane itself refuses when a newer start holds it) and logs it. The cancel path sends no
// event for the lane either: "Now watching" reads it on its next refresh, and the next start
// sees the free slot at once.
func (s *Service) laneReleaser(clientID string, release func() bool) func() {
	if release == nil {
		return func() {}
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			if release() && s.ports.Logger != nil {
				s.ports.Logger.Debug().Str("clientId", clientID).Msg("profiles: Failed stream start freed the relayed playback lane")
			}
		})
	}
}

// Install connects the viewer sessions to the relayed playback lane and to the debrid streams. It
// runs each time the profiles runtime is installed; the registry's checks start once.
func (s *Service) Install() {
	viewers := s.viewers()
	if viewers == nil {
		return
	}
	lane := s.lane()
	// The relayed lane takes a viewing slot too.
	viewers.SetRelayedBusy(func() (int64, string, bool) {
		p, busy := lane.ActiveOwner()
		if !busy {
			return 0, "", false
		}
		if s.laneHeldByViewer(viewers, p) {
			// A browser playing directly holds the lane and its viewer session: one device, one
			// slot (its session counts it).
			return 0, "", false
		}
		if p == nil {
			return 0, "", true
		}
		return p.ID, p.Name, true
	})
	lane.SetCapacityFunc(func(p *profiles.Profile, clientID string) error {
		var pid int64
		if p != nil {
			pid = p.ID
		}
		return viewers.Capacity(pid, clientID)
	})
	// A session that ends (disconnect, idle, Settings → Stop, another device of the same profile)
	// stops its client's pending debrid resolve.
	ended := OnSessionEnded(func() StreamCanceller {
		if streams := s.streams(); streams != nil {
			return streams
		}
		return nil
	}, s.ports.Logger)
	viewers.SetOnRelease(func(vs sessions.ViewerSession, reason sessions.Reason) {
		ended(vs, reason)
		s.endClaim(vs, reason)
		if s.ports.OnStopped != nil {
			s.ports.OnStopped(vs.ClientID, vs.ProfileID)
		}
	})
	if streams := s.streams(); streams != nil {
		streams.SetDirectStreamObserver(func(clientId string, info playback.DirectStreamInfo, ev playback.DirectStreamEvent) {
			switch ev {
			case playback.DirectStreamResolving:
				viewers.SetTitle(clientId, info.MediaId, info.EpisodeNumber, info.MediaTitle)
			case playback.DirectStreamReady:
				viewers.SetState(clientId, info.MediaId, info.EpisodeNumber, sessions.StateReady)
			case playback.DirectStreamFailed:
				// The session the failed stream was started for, by id (#256); a stream started
				// without one (a plugin) by its episode, as before.
				if info.SessionId != "" {
					_, _ = viewers.ReleaseByID(info.SessionId, sessions.ReasonFailed)
					return
				}
				viewers.Release(clientId, info.MediaId, info.EpisodeNumber, sessions.ReasonFailed)
			}
		})
	}
	s.startChecks(viewers)
}

// startChecks starts the registry's idle and disconnect checks, once and never after Close.
func (s *Service) startChecks(viewers sessions.Registry) {
	s.checksMu.Lock()
	defer s.checksMu.Unlock()
	if s.checksStarted || s.closed {
		return
	}
	s.checksStarted = true
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.stopChecks, s.checksDone = cancel, done
	go func() {
		defer close(done)
		viewers.Run(ctx, 10*time.Second)
	}()
}

// Close stops the registry's idle and disconnect checks and waits for them to end (a check only
// frees the slots of idle and disconnected sessions, which doesn't block). Before, nothing stopped
// them: every Service left one running, also after the server stopped. Install no longer starts
// them afterwards. It can be called again.
func (s *Service) Close() {
	s.checksMu.Lock()
	s.closed = true
	cancel, done := s.stopChecks, s.checksDone
	s.checksMu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// StreamCanceller is the part of the debrid stream start a viewer session's end uses.
type StreamCanceller interface {
	CancelDirectStreamOf(clientId, sessionId string, opts *playback.CancelStreamOptions) bool
}

// OnSessionEnded is the viewer sessions' OnRelease: it cancels the pending debrid resolve of the
// stream started for that session (the torrent stays on the debrid service; a newer start of the
// same device keeps its stream, #256) and logs the end. streams is read when a session ends (nil:
// nothing to cancel).
func OnSessionEnded(streams func() StreamCanceller, logger *zerolog.Logger) func(sessions.ViewerSession, sessions.Reason) {
	return func(s sessions.ViewerSession, reason sessions.Reason) {
		if c := streams(); c != nil {
			// The other reasons send the device "viewer-session-ended"; a "stopped" sends nothing,
			// so a start it stops is told to the device by the stream.
			c.CancelDirectStreamOf(s.ClientID, s.ID, &playback.CancelStreamOptions{RemoveTorrent: false,
				NotifyStartStopped: reason == sessions.ReasonStopped})
		}
		logger.Debug().Str("session", s.ID).Int64("profileId", s.ProfileID).Str("reason", string(reason)).Msg("profiles: Viewer session ended")
	}
}
