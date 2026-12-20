package webapi

// Garceslab Anime phase 2: viewer sessions (docs/features/phase2-direct-play.md). The websocket
// side of them: a session's disconnect grace starts when its client's last websocket closes.
// (Refactor step S-19 (b) moved this from internal/handlers/profiles_viewers.go, next to the
// websocket handler that calls it.)

// viewerWebsocketConnected / viewerWebsocketDisconnected: the disconnect grace of
// a session starts when its client's last websocket closes.
func (h *Handler) viewerWebsocketConnected(clientID string) {
	if viewers := h.App.ViewerSessions(); viewers != nil {
		viewers.ClientConnected(clientID)
	}
}

func (h *Handler) viewerWebsocketDisconnected(clientID string) {
	viewers := h.App.ViewerSessions()
	if viewers == nil {
		return
	}
	for _, id := range h.App.WSEventManager().GetClientIds() {
		if id == clientID {
			return // another connection of the same client is still open
		}
	}
	viewers.ClientDisconnected(clientID)
}
