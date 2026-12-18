package webapi

// Garceslab Anime phase 2: the "Now watching" routes of the viewer sessions
// (docs/features/phase2-direct-play.md). Up to SEANIME_MAX_VIEWERS (3) devices play a debrid link
// directly at the same time, each in its own session; the relayed playbacks keep the single
// playback lane of phase 1, which takes one of the slots too. Moved here from
// internal/handlers/profiles_viewers.go in refactor step S-12; the playback glue stays there.

import (
	"net/http"
	"seanime/internal/modules/profiles/contracts/sessions"
	"seanime/internal/shared/httpx"
	"strings"

	"github.com/labstack/echo/v4"
)

// registerProfileViewerRoutes adds the "Now watching" routes (Settings → Profiles).
func (h *Handler) registerProfileViewerRoutes(v1 *echo.Group) {
	v1.GET("/profiles/viewers", h.HandleGetViewerSessions)
	v1.POST("/profiles/viewers/:sessionId/stop", h.HandleStopViewerSession)
}

// ViewerSessionsResponse is the "Now watching" list.
type ViewerSessionsResponse struct {
	Max      int                      `json:"max"`
	Sessions []sessions.ViewerSession `json:"sessions"`
	// Relayed is the profile playing through the server (single lane), if any.
	Relayed *ViewerRelayedPlayback `json:"relayed,omitempty"`
}

// ViewerRelayedPlayback is the playback that holds the relayed lane.
type ViewerRelayedPlayback struct {
	ProfileID   int64  `json:"profileId"`
	ProfileName string `json:"profileName"`
}

// HandleGetViewerSessions
//
//	@summary returns who is watching right now (viewer sessions and the relayed playback).
//	@route /api/v1/profiles/viewers [GET]
//	@returns webapi.ViewerSessionsResponse
func (h *Handler) HandleGetViewerSessions(c echo.Context) error {
	viewers := h.viewers
	if viewers == nil || !h.runtimeOn() {
		return h.profilesUnavailable(c)
	}
	ret := ViewerSessionsResponse{Max: viewers.Max(), Sessions: viewers.List()}
	if h.lane != nil {
		if p, busy := h.lane.ActiveOwner(); busy {
			r := &ViewerRelayedPlayback{ProfileName: "Guest"}
			if p != nil {
				r.ProfileID, r.ProfileName = p.ID, p.Name
			}
			ret.Relayed = r
		}
	}
	return httpx.Data(c, ret)
}

// HandleStopViewerSession
//
//	@summary ends a viewer session and frees its slot.
//	@desc The device is told its session ended; a debrid link still being resolved for it is cancelled.
//	@route /api/v1/profiles/viewers/{sessionId}/stop [POST]
//	@param sessionId - string - true - "The session ID"
//	@returns bool
func (h *Handler) HandleStopViewerSession(c echo.Context) error {
	viewers := h.viewers
	if viewers == nil || !h.runtimeOn() {
		return h.profilesUnavailable(c)
	}
	if _, err := viewers.ReleaseByID(strings.TrimSpace(c.Param("sessionId")), sessions.ReasonAdmin); err != nil {
		return httpx.StatusError(c, http.StatusNotFound, err)
	}
	return httpx.Data(c, true)
}
