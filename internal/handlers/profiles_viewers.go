package handlers

// Garceslab Anime phase 2: viewer sessions (internal/modules/profiles/application/sessions,
// docs/features/phase2-direct-play.md). The "Now watching" routes are the profiles module's
// (internal/modules/profiles/webapi/profiles_viewers.go, refactor step S-12); the playback glue
// below stays here until the playback module (S-15). Up to SEANIME_MAX_VIEWERS (3) devices play a
// debrid link directly at the same time, each in its own session; the relayed
// playbacks (web browser, torrent streams, library files, transcoding) keep the
// single playback lane of phase 1, which takes one of the slots too.

import (
	"errors"
	"net/http"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"

	"github.com/labstack/echo/v4"
)

// acquireDirectSession takes a viewing slot for a direct debrid stream of the
// requesting client. Without profiles (or viewer sessions) it does nothing.
func (h *Handler) acquireDirectSession(c echo.Context, clientID string, mediaID, episode int) error {
	viewers := h.App.ViewerSessions()
	if viewers == nil {
		return nil
	}
	req := sessions.AcquireRequest{
		ClientID: clientID,
		MediaID:  mediaID,
		Episode:  episode,
		Device:   sessions.DeviceLabel(requestPlatform(c), c.Request().Header.Get("User-Agent")),
	}
	if p := profiles.FromContext(c.Request().Context()); p != nil {
		req.ProfileID, req.ProfileName = p.ID, p.Name
	}
	_, err := viewers.Acquire(req)
	return err
}

// acquireRelayedLane takes the single relayed playback lane (phase 1) for the
// requesting client, and ends its direct session: the device now plays through
// the server instead.
func (h *Handler) acquireRelayedLane(c echo.Context, clientID string) error {
	rt := h.App.ProfilesRuntime
	if rt == nil {
		return nil
	}
	if err := rt.Lane.AcquireFor(profiles.FromContext(c.Request().Context()), clientID); err != nil {
		return err
	}
	if rt.Viewers != nil && clientID != "" {
		rt.Viewers.Release(clientID, 0, 0, sessions.ReasonNewSession)
	}
	return nil
}

// respondPlaybackSlotError answers 409 for LANES_FULL and PLAYBACK_BUSY.
func (h *Handler) respondPlaybackSlotError(c echo.Context, err error) error {
	if errors.Is(err, sessions.ErrLanesFull) || errors.Is(err, profiles.ErrPlaybackBusy) {
		return h.RespondWithStatusError(c, http.StatusConflict, err)
	}
	if errors.Is(err, sessions.ErrNoClientID) {
		return h.RespondWithStatusError(c, http.StatusBadRequest, err)
	}
	return h.RespondWithError(c, err)
}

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
