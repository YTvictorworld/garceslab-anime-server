package debridstream

// Cancelling a debrid stream (refactor step S-15 (a) split it out of stream.go): the relayed
// stream, or one client's direct stream, optionally removing the release from the service.

import (
	"seanime/internal/events"
)

// cancelStream cancels the relayed stream (upstream behaviour).
func (s *StreamManager) cancelStream(opts *CancelStreamOptions) {
	if s.repository.directStreamManager != nil {
		s.repository.directStreamManager.CloseOpen("")
	}

	s.mu.Lock()
	slot := s.relayed
	s.relayed = nil
	s.mu.Unlock()

	s.repository.wsEventManager.SendEvent(events.HideIndefiniteLoader, "debridstream")

	s.stopSlot(slot, opts)
}

// cancelClientStream cancels the direct stream of clientId (Garceslab Anime). It
// reports false when the client has no direct stream, so callers can fall back
// to cancelStream (the relayed stream, upstream behaviour).
func (s *StreamManager) cancelClientStream(clientId string, opts *CancelStreamOptions) bool {
	return s.cancelClientStreamIf(clientId, opts, func(*streamSlot) bool { return true })
}

// cancelClientStreamOf cancels the direct stream of clientId only if it was started for viewer
// session sessionId, or without a session (a plugin's start, cancelled with the device's session
// as before #256): when a session ends, a newer start of the same device, which took a new
// session, keeps its stream.
func (s *StreamManager) cancelClientStreamOf(clientId, sessionId string, opts *CancelStreamOptions) bool {
	if sessionId == "" {
		return false
	}
	return s.cancelClientStreamIf(clientId, opts, func(slot *streamSlot) bool {
		return slot.sessionId == sessionId || slot.sessionId == ""
	})
}

// cancelClientStreamIf cancels the direct stream of clientId if owned says so (checked under the
// lock that takeSlot holds when it replaces the stream).
func (s *StreamManager) cancelClientStreamIf(clientId string, opts *CancelStreamOptions, owned func(*streamSlot) bool) bool {
	if clientId == "" {
		return false
	}
	s.mu.Lock()
	slot, ok := s.direct[clientId]
	ok = ok && owned(slot)
	if ok {
		delete(s.direct, clientId)
	}
	s.mu.Unlock()
	if !ok {
		return false
	}
	s.eventsFor(slot).SendEvent(events.HideIndefiniteLoader, "debridstream")
	s.stopSlot(slot, opts)
	return true
}

// stopSlot cancels a slot's download and playback subscriber and, if asked,
// removes its torrent from the debrid service.
func (s *StreamManager) stopSlot(slot *streamSlot, opts *CancelStreamOptions) {
	if slot == nil {
		return
	}
	torrentItemId := slot.stop()
	if opts == nil || !opts.RemoveTorrent || torrentItemId == "" {
		return
	}
	provider, err := s.repository.GetProvider()
	if err != nil {
		s.repository.logger.Err(err).Msg("debridstream: Failed to remove torrent")
		return
	}
	if err := provider.DeleteTorrent(torrentItemId); err != nil {
		s.repository.logger.Err(err).Msg("debridstream: Failed to remove torrent")
	}
}
