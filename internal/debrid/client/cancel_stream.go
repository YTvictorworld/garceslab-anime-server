package debrid_client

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
	if clientId == "" {
		return false
	}
	s.mu.Lock()
	slot, ok := s.direct[clientId]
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
