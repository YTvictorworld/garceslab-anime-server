package debridstream

// The stream slots (refactor step S-15 (a) split them out of stream.go): Garceslab Anime
// (phase 2) keeps one slot for the relayed stream and one per client for direct streams, so
// several TVs resolve and watch at once; a slot's events go only to its client.

import (
	"context"
	"seanime/internal/events"
	"sync"

	"github.com/samber/mo"
)

// streamSlot is the state of one stream (upstream's former StreamManager fields).
type streamSlot struct {
	mu                    sync.Mutex // guards the fields below the ids
	clientId              string
	isDirect              bool
	sessionId             string // the viewer session a direct stream was started for ("": none, #256)
	playbackType          StreamPlaybackType
	mediaId               int
	episodeNumber         int
	mediaTitle            string
	currentTorrentItemId  string
	downloadCtxCancelFunc context.CancelFunc
	currentStreamUrl      string

	stopped bool
	stopCh  chan struct{} // closed by stop (made by done)
}

// takeSlot gives the new stream its slot and stops the streams it replaces: a
// direct stream replaces its client's previous stream (direct or relayed); a
// relayed stream replaces the relayed stream (any client) and its client's
// direct stream. Other clients' direct streams are left alone.
func (s *StreamManager) takeSlot(opts *StartStreamOptions) *streamSlot {
	slot, _ := s.takeSlotFor(opts, "", nil)
	return slot
}

// takeSlotFor is takeSlot for a start that took viewer session sessionId (direct streams only):
// the session's end cancels this stream only while it is still the client's (#256). current
// (nil: no check) reports whether that session is still the client's; it is checked under the
// lock, so a start that a newer one replaced while it was preparing fails with
// ErrStartSuperseded (ErrStartSessionEnded if the session ended for another reason, #263) and
// never takes the newer start's stream.
//
// The start's options become the previous stream options (GetPreviousStreamOptions) under the same
// lock, only once it has its slot: a superseded start arriving late must not overwrite the
// newer start's options (#263).
func (s *StreamManager) takeSlotFor(opts *StartStreamOptions, sessionId string, current func() error) (*streamSlot, error) {
	slot := &streamSlot{
		clientId:      opts.ClientId,
		isDirect:      opts.PlaybackType.TakesViewerSession() && opts.ClientId != "",
		mediaId:       opts.MediaId,
		episodeNumber: opts.EpisodeNumber,
		playbackType:  opts.PlaybackType,
	}
	if slot.isDirect {
		slot.sessionId = sessionId
	}
	var replaced []*streamSlot
	s.mu.Lock()
	// The registry never calls the streams while it holds its lock, so asking it here can't
	// deadlock (lock order: streams, then registry).
	if slot.isDirect && current != nil {
		if err := current(); err != nil {
			s.mu.Unlock()
			return nil, err
		}
	}
	s.repository.previousStreamOptions = mo.Some(opts)
	if prev, ok := s.direct[opts.ClientId]; ok && opts.ClientId != "" {
		replaced = append(replaced, prev)
		delete(s.direct, opts.ClientId)
	}
	if slot.isDirect {
		if s.relayed != nil && s.relayed.clientId == opts.ClientId {
			replaced = append(replaced, s.relayed)
			s.relayed = nil
		}
		s.direct[opts.ClientId] = slot
	} else {
		if s.relayed != nil {
			replaced = append(replaced, s.relayed)
		}
		s.relayed = slot
	}
	s.mu.Unlock()
	for _, prev := range replaced {
		prev.stop()
	}
	return slot, nil
}

// eventsFor returns where a slot's status events go: only its client for a
// direct stream, the repository's event manager (broadcast) for a relayed one.
func (s *StreamManager) eventsFor(slot *streamSlot) events.WSEventManagerInterface {
	if slot != nil && slot.isDirect {
		return &clientEvents{WSEventManagerInterface: s.repository.wsEventManager, clientId: slot.clientId}
	}
	return s.repository.wsEventManager
}

// clientEvents turns SendEvent into SendEventTo(clientId).
type clientEvents struct {
	events.WSEventManagerInterface
	clientId string
}

func (c *clientEvents) SendEvent(t string, payload interface{}) {
	c.WSEventManagerInterface.SendEventTo(c.clientId, t, payload)
}

// notifyDirect tells the observer (the viewer sessions registry) how a direct stream went.
func (s *StreamManager) notifyDirect(slot *streamSlot, ev DirectStreamEvent) {
	if slot == nil || !slot.isDirect || slot.isStopped() {
		return
	}
	if f := s.repository.directStreamObserver; f != nil {
		slot.mu.Lock()
		info := DirectStreamInfo{MediaId: slot.mediaId, EpisodeNumber: slot.episodeNumber, MediaTitle: slot.mediaTitle, SessionId: slot.sessionId}
		slot.mu.Unlock()
		f(slot.clientId, info, ev)
	}
}

// streamURL returns the stream URL of the client's direct stream, else of the relayed stream.
func (s *StreamManager) streamURL(clientId string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slot, ok := s.direct[clientId]; ok && clientId != "" {
		return slot.streamURL()
	}
	if s.relayed != nil {
		return s.relayed.streamURL()
	}
	return ""
}

// directClientIds returns the clients with a direct stream.
func (s *StreamManager) directClientIds() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ret := make([]string, 0, len(s.direct))
	for id := range s.direct {
		ret = append(ret, id)
	}
	return ret
}

// begin records the torrent being streamed and the cancel func of its download
// loop. It reports false when the slot was stopped meanwhile.
func (sl *streamSlot) begin(torrentItemId string, cancel context.CancelFunc) bool {
	sl.mu.Lock()
	defer sl.mu.Unlock()
	if sl.stopped {
		return false
	}
	sl.currentTorrentItemId = torrentItemId
	sl.downloadCtxCancelFunc = cancel
	return true
}

func (sl *streamSlot) cancelDownload() {
	sl.mu.Lock()
	cancel := sl.downloadCtxCancelFunc
	sl.downloadCtxCancelFunc = nil
	sl.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (sl *streamSlot) setStreamURL(u string) {
	sl.mu.Lock()
	sl.currentStreamUrl = u
	sl.mu.Unlock()
}

func (sl *streamSlot) streamURL() string {
	sl.mu.Lock()
	defer sl.mu.Unlock()
	return sl.currentStreamUrl
}

func (sl *streamSlot) isStopped() bool {
	sl.mu.Lock()
	defer sl.mu.Unlock()
	return sl.stopped
}

// done returns a channel that is closed once the slot is stopped (already closed if it is).
func (sl *streamSlot) done() <-chan struct{} {
	sl.mu.Lock()
	defer sl.mu.Unlock()
	if sl.stopCh == nil {
		sl.stopCh = make(chan struct{})
		if sl.stopped {
			close(sl.stopCh)
		}
	}
	return sl.stopCh
}

// stop cancels the slot's goroutines and returns its torrent item id.
func (sl *streamSlot) stop() string {
	sl.mu.Lock()
	if !sl.stopped && sl.stopCh != nil {
		close(sl.stopCh)
	}
	sl.stopped = true
	cancel := sl.downloadCtxCancelFunc
	sl.downloadCtxCancelFunc = nil
	sl.currentStreamUrl = ""
	id := sl.currentTorrentItemId
	sl.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return id
}

// setTorrentItemId records the torrent being streamed after a fallback.
func (sl *streamSlot) setTorrentItemId(id string) {
	sl.mu.Lock()
	sl.currentTorrentItemId = id
	sl.mu.Unlock()
}
