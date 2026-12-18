package handlers

// Garceslab Anime phase 2: viewer sessions (internal/modules/profiles/application/sessions,
// docs/features/phase2-direct-play.md). The "Now watching" routes are the profiles module's
// (internal/modules/profiles/webapi/profiles_viewers.go, refactor step S-12) and the playback
// glue the playback module's (S-15); what stays here is the websocket side: a session's
// disconnect grace starts when its client's last websocket closes.

import (
	"github.com/labstack/echo/v4"
)

// Starting a debrid stream with its viewing slot (a direct stream takes a viewer session, a
// relayed one the playback lane) is the playback module's since refactor step S-15 (d):
// internal/modules/playback/application/viewersessions and webapi/debrid.go.

func requestPlatform(c echo.Context) string {
	p, _ := c.Get(clientPlatformHeader).(string)
	return p
}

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
	for _, id := range h.App.WSEventManager.GetClientIds() {
		if id == clientID {
			return // another connection of the same client is still open
		}
	}
	viewers.ClientDisconnected(clientID)
}

// The per-device manual progress tracking moved to the playback module (refactor step S-15 (c):
// internal/modules/playback/application/manualtracking and webapi/playback_manager.go).

// desktopMediaPlayersFeature is the name in the answer of a stream start that asks for the parked
// desktop media player (playbackType "default").
const desktopMediaPlayersFeature = "Desktop media players"
