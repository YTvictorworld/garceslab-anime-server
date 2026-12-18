package handlers

import (
	"errors"
	"net/http"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// The desktop playback manager and the old global manual progress tracking are parked
// (internal/parked/mediaplayers, issue #143). These three routes stay because the TV's direct play
// uses them: a client with a viewer session (Garceslab Anime phase 2, internal/modules/profiles/application/sessions)
// gets its own tracking. Without viewer sessions they answer 501 feature_parked.

// manualTrackingFeature is the name in the answer of the parked part of these routes.
const manualTrackingFeature = "Manual progress tracking"

// desktopMediaPlayersFeature is the name in the answer of a stream start that asks for the parked
// desktop media player (playbackType "default").
const desktopMediaPlayersFeature = "Desktop media players"

// errNothingTracked is the 404 of sync-current-progress for a client with viewer sessions on but
// no tracked episode.
var errNothingTracked = errors.New("nothing is being tracked on this device")

// HandlePlaybackSyncCurrentProgress
//
//	@summary updates the AniList progress of the currently playing media.
//	@desc This is called after 'Update progress' is clicked when watching a media.
//	@desc This route returns the media ID of the currently playing media, so the client can refetch the media entry data.
//	@route /api/v1/playback-manager/sync-current-progress [POST]
//	@returns int
func (h *Handler) HandlePlaybackSyncCurrentProgress(c echo.Context) error {
	// Garceslab Anime phase 2: the requesting client's own tracking.
	if mediaID, handled, err := h.syncSessionManualTracking(c); handled {
		if err != nil {
			return h.RespondWithError(c, err)
		}
		return h.RespondWithData(c, mediaID)
	}
	if h.App.ViewerSessions() != nil {
		// Viewer sessions are on, so this is not the parked global tracking: this device simply
		// isn't tracking an episode (it never started one, or it already ended).
		return h.RespondWithStatusError(c, http.StatusNotFound, errNothingTracked)
	}
	// The desktop players' and the global manual tracking's progress are parked.
	return parking.Respond(c, manualTrackingFeature)
}

// HandlePlaybackStartManualTracking
//
//	@summary starts manual tracking of a media.
//	@desc Used for tracking progress of media that is not played through any integrated media player.
//	@desc This should only be used for trackable episodes (episodes that count towards progress).
//	@desc This returns 'true' if the tracking was successfully started.
//	@route /api/v1/playback-manager/manual-tracking/start [POST]
//	@returns bool
func (h *Handler) HandlePlaybackStartManualTracking(c echo.Context) error {
	type body struct {
		MediaId       int    `json:"mediaId"`
		EpisodeNumber int    `json:"episodeNumber"`
		ClientId      string `json:"clientId"`
	}
	b := new(body)
	if err := c.Bind(b); err != nil {
		return h.RespondWithError(c, err)
	}

	b.ClientId = getRequestClientId(c, b.ClientId)

	// Garceslab Anime phase 2: a client with a viewer session (it plays a debrid
	// link directly) gets its own tracking.
	if handled, err := h.startSessionManualTracking(c, b.ClientId, b.MediaId, b.EpisodeNumber); handled {
		if err != nil {
			return h.RespondWithError(c, err)
		}
		return h.RespondWithData(c, true)
	}
	// Without viewer sessions this was the global manual tracking, which is parked.
	return parking.Respond(c, manualTrackingFeature)
}

// HandlePlaybackCancelManualTracking
//
//	@summary cancels manual tracking of a media.
//	@desc This will stop the server from expecting progress updates for the media.
//	@route /api/v1/playback-manager/manual-tracking/cancel [POST]
//	@returns bool
func (h *Handler) HandlePlaybackCancelManualTracking(c echo.Context) error {
	// Optional (Garceslab Anime): the episode whose tracking ends, so a late
	// cancel of the previous episode doesn't end the session of the next one.
	type body struct {
		MediaId       int `json:"mediaId"`
		EpisodeNumber int `json:"episodeNumber"`
	}
	var b body
	_ = c.Bind(&b)

	if h.cancelSessionManualTracking(c, b.MediaId, b.EpisodeNumber) {
		return h.RespondWithData(c, true)
	}
	// Without viewer sessions this was the global manual tracking, which is parked.
	return parking.Respond(c, manualTrackingFeature)
}
