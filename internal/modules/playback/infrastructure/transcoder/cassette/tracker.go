package cassette

import (
	"seanime/internal/util"
	"time"

	"github.com/rs/zerolog"
)

// ClientInfo represents a snapshot of client consumption
type ClientInfo struct {
	Client string
	// Session is the session the client is playing (several clients may share one).
	Session SessionKey
	Quality *Quality
	Audio   int32 // -1 means "unchanged / not set".
	Head    int32 // -1 means "unchanged / not set".
}

// ClientTracker monitors client activity and cleans up idle resources
type ClientTracker struct {
	clients   map[string]ClientInfo
	visitDate map[string]time.Time
	lastUsage map[SessionKey]time.Time

	// qualityActive and audioActive track the last time a segment was requested
	qualityActive map[SessionKey]map[Quality]time.Time // session -> quality -> last used
	audioActive   map[SessionKey]map[int32]time.Time   // session -> audio  -> last used

	cassette      *Cassette
	deletedStream chan SessionKey
	// closedSession carries the sessions ended by CloseSession or destroyed: the tracker forgets
	// them (with random keys per playback, keeping them would grow its maps without end).
	closedSession chan SessionKey
	// inspect runs a function on the loop (tests read the tracker's maps through it).
	inspect chan func()
	logger  *zerolog.Logger
	killCh  chan struct{}
}

// NewClientTracker creates and starts a client tracker
func NewClientTracker(c *Cassette) *ClientTracker {
	t := &ClientTracker{
		clients:       make(map[string]ClientInfo),
		visitDate:     make(map[string]time.Time),
		lastUsage:     make(map[SessionKey]time.Time),
		qualityActive: make(map[SessionKey]map[Quality]time.Time),
		audioActive:   make(map[SessionKey]map[int32]time.Time),
		cassette:      c,
		deletedStream: make(chan SessionKey, 256),
		closedSession: make(chan SessionKey, 64),
		inspect:       make(chan func()),
		logger:        c.logger,
		killCh:        make(chan struct{}),
	}
	go t.run()
	return t
}

// Stop shuts down the tracker
func (t *ClientTracker) Stop() {
	select {
	case <-t.killCh:
	default:
		close(t.killCh)
	}
}

// ---------------------------------------------------------------------------
// Event loop
// ---------------------------------------------------------------------------

// run runs the event loop until Stop. A panic while handling an event is logged and the loop goes
// on with the next one: a dead tracker would never reap an idle session or pipeline again.
func (t *ClientTracker) run() {
	for !t.loop() {
	}
}

// loop handles events until Stop (it returns true) or a panic (it returns false).
func (t *ClientTracker) loop() (stopped bool) {
	defer util.RecoverInModule(panicModule)
	const (
		inactiveTimeout      = 1 * time.Hour
		pipelineIdleTimeout  = 15 * time.Second
		pipelineTickInterval = 5 * time.Second
	)

	sessionTicker := time.NewTicker(inactiveTimeout)
	pipelineTicker := time.NewTicker(pipelineTickInterval)
	defer sessionTicker.Stop()
	defer pipelineTicker.Stop()

	for {
		select {
		case <-t.killCh:
			return true

		case info, ok := <-t.cassette.clientChan:
			if !ok {
				return true
			}
			runHook(t.cassette.settings.hooks.clientUpdate)
			t.handleClientUpdate(info)

		case <-sessionTicker.C:
			t.purgeInactive(inactiveTimeout)

		case <-pipelineTicker.C:
			t.purgeIdlePipelines(pipelineIdleTimeout)

		case key := <-t.deletedStream:
			t.maybeDestroySession(key)

		case key := <-t.closedSession:
			t.forgetSession(key)

		case f := <-t.inspect:
			f()
		}
	}
}

func (t *ClientTracker) handleClientUpdate(info ClientInfo) {
	old, exists := t.clients[info.Client]

	// merge partial updates
	if exists && old.Session == info.Session {
		if info.Quality == nil {
			info.Quality = old.Quality
		}
		if info.Audio == -1 {
			info.Audio = old.Audio
		}
		if info.Head == -1 {
			info.Head = old.Head
		}
	}
	t.clients[info.Client] = info
	t.visitDate[info.Client] = time.Now()
	t.lastUsage[info.Session] = time.Now()

	// record the last-active timestamp for the quality and audio track
	if info.Quality != nil {
		if t.qualityActive[info.Session] == nil {
			t.qualityActive[info.Session] = make(map[Quality]time.Time)
		}
		t.qualityActive[info.Session][*info.Quality] = time.Now()
	}
	if info.Audio >= 0 {
		if t.audioActive[info.Session] == nil {
			t.audioActive[info.Session] = make(map[int32]time.Time)
		}
		t.audioActive[info.Session][info.Audio] = time.Now()
	}

	if !exists {
		return
	}
	if old.Session != info.Session {
		t.killSessionIfDead(old.Session)
		return
	}
	// kill orphaned heads when playhead jumps far
	if old.Head != -1 && abs32(info.Head-old.Head) > 100 {
		t.killOrphanedHeads(old.Session, old.Quality, old.Audio)
	}
}

func (t *ClientTracker) purgeInactive(timeout time.Duration) {
	for client, date := range t.visitDate {
		if time.Since(date) < timeout {
			continue
		}
		info := t.clients[client]
		if !t.killSessionIfDead(info.Session) {
			t.killOrphanedHeads(info.Session, info.Quality, info.Audio)
		}
		delete(t.clients, client)
		delete(t.visitDate, client)
	}
}

// purgeIdlePipelines kills pipelines whose last request is older than timeout
func (t *ClientTracker) purgeIdlePipelines(timeout time.Duration) {
	for key, qualities := range t.qualityActive {
		for q, lastUsed := range qualities {
			if time.Since(lastUsed) < timeout {
				continue
			}
			if t.killQualityIfDead(key, q) {
				delete(qualities, q)
			}
		}
		if len(qualities) == 0 {
			delete(t.qualityActive, key)
		}
	}
	for key, audios := range t.audioActive {
		for audio, lastUsed := range audios {
			if time.Since(lastUsed) < timeout {
				continue
			}
			if t.killAudioIfDead(key, audio) {
				delete(audios, audio)
			}
		}
		if len(audios) == 0 {
			delete(t.audioActive, key)
		}
	}
}

// session / pipeline reaping

func (t *ClientTracker) killSessionIfDead(key SessionKey) bool {
	for _, c := range t.clients {
		if c.Session == key {
			return false
		}
	}
	t.logger.Trace().Str("session", string(key)).Msg("cassette: reaping idle session")
	s := t.cassette.lookupSession(key)
	if s == nil {
		return false
	}
	s.Kill() // doesn't wait for ffmpeg to exit: a stuck one must not stall the tracker

	// Schedule full destruction after a cooldown
	go func() {
		defer util.RecoverInModule(panicModule)
		select {
		case <-t.killCh:
			return
		case <-time.After(4 * time.Hour):
			t.deletedStream <- key
		}
	}()
	return true
}

// sessionClosed tells the tracker a session ended, so it forgets it. It waits only for the loop
// to take the key (the loop never waits for the caller), or for the tracker to stop.
func (t *ClientTracker) sessionClosed(key SessionKey) {
	select {
	case t.closedSession <- key:
	case <-t.killCh:
	}
}

// forgetSession drops everything the tracker keeps about an ended session: its last use, its
// pipelines' last requests, and the clients that were playing it.
func (t *ClientTracker) forgetSession(key SessionKey) {
	delete(t.lastUsage, key)
	delete(t.qualityActive, key)
	delete(t.audioActive, key)
	for client, info := range t.clients {
		if info.Session == key {
			delete(t.clients, client)
			delete(t.visitDate, client)
		}
	}
}

func (t *ClientTracker) maybeDestroySession(key SessionKey) {
	if time.Since(t.lastUsage[key]) < 4*time.Hour {
		return
	}
	// Destroying waits (boundedly) for the session's ffmpeg to exit: not on the tracker's loop.
	go func() {
		defer util.RecoverInModule(panicModule)
		t.cassette.destroySession(key)
	}()
}

func (t *ClientTracker) killAudioIfDead(key SessionKey, audio int32) bool {
	for _, c := range t.clients {
		if c.Session == key && c.Audio == audio {
			return false
		}
	}
	t.logger.Trace().Int32("audio", audio).Str("session", string(key)).Msg("cassette: reaping idle audio pipeline")
	s := t.cassette.lookupSession(key)
	if s == nil {
		return false
	}
	// Drop the pipeline under the lock, stop it after (Pipeline.Kill waits for ffmpeg to exit).
	s.audiosMu.Lock()
	p, ok := s.audios[audio]
	delete(s.audios, audio)
	if ok {
		s.droppedAudios[audio] = p
	}
	s.audiosMu.Unlock()
	if ok {
		p.Stop() // doesn't wait for ffmpeg to exit: a stuck one must not stall the tracker
	}
	return true
}

func (t *ClientTracker) killQualityIfDead(key SessionKey, q Quality) bool {
	for _, c := range t.clients {
		if c.Session == key && c.Quality != nil && *c.Quality == q {
			return false
		}
	}
	t.logger.Trace().Str("quality", string(q)).Str("session", string(key)).
		Msg("cassette: reaping idle video pipeline")
	s := t.cassette.lookupSession(key)
	if s == nil {
		return false
	}
	// Drop the pipeline under the lock, stop it after (Pipeline.Kill waits for ffmpeg to exit).
	s.videosMu.Lock()
	p, ok := s.videos[q]
	delete(s.videos, q)
	if ok {
		s.droppedVideos[q] = p
	}
	s.videosMu.Unlock()
	if ok {
		p.Stop() // doesn't wait for ffmpeg to exit: a stuck one must not stall the tracker
	}
	return true
}

func (t *ClientTracker) killOrphanedHeads(key SessionKey, quality *Quality, audio int32) {
	s := t.cassette.lookupSession(key)
	if s == nil {
		return
	}

	reapPipeline := func(p *Pipeline) {
		p.headsMu.Lock()
		defer p.headsMu.Unlock()
		for eid, h := range p.heads {
			if h.segment == -1 {
				continue
			}
			dist := int32(99999)
			for _, c := range t.clients {
				if c.Head == -1 {
					continue
				}
				if d := abs32(c.Head - h.segment); d < dist {
					dist = d
				}
			}
			if dist > 20 {
				t.logger.Trace().Int("eid", eid).Msg("cassette: reaping orphaned encoder head")
				p.killHeadLocked(eid)
			}
		}
	}

	// The locks are released by defer: a panic recovered by the loop must leave none held.
	if quality != nil {
		func() {
			s.videosMu.Lock()
			defer s.videosMu.Unlock()
			if p, ok := s.videos[*quality]; ok {
				reapPipeline(p)
			}
		}()
	}
	if audio != -1 {
		func() {
			s.audiosMu.Lock()
			defer s.audiosMu.Unlock()
			if p, ok := s.audios[audio]; ok {
				reapPipeline(p)
			}
		}()
	}
}
