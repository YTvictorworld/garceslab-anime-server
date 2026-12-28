package webapi

import (
	"errors"
	"net/http"
	"seanime/internal/modules/playback/application/manualtracking"
	"seanime/internal/modules/playback/application/playbacksession"
	"seanime/internal/modules/playback/application/viewersessions"
	"seanime/internal/modules/profiles/contracts/sessions"
	"seanime/internal/player"
	"seanime/internal/releases/localfile"
	"seanime/internal/shared/httpx"
	"seanime/internal/shared/parking"
	"strings"

	"github.com/labstack/echo/v4"
)

// The desktop playback manager and the old global manual progress tracking are parked
// (internal/parked/mediaplayers, issue #143). These three routes stay because the TV's direct play
// uses them: a client with a viewer session (Garceslab Anime phase 2, internal/modules/profiles/application/sessions)
// gets its own tracking (application/manualtracking). Without viewer sessions they answer 501
// feature_parked. Refactor step S-15 (c) moved them here from internal/handlers; the file keeps
// its name, so the web's endpoint group (PLAYBACK_MANAGER) doesn't change.

// Ports are what the handlers need from the legacy request middleware and from the players.
type Ports struct {
	// ClientID is the client id the client identity middleware resolved ("" if none).
	ClientID func(c echo.Context) string
	// PresentedClientID is the client id the request named itself ("" if it named none: a native
	// video player's playlist or segment request). nil: ClientID.
	PresentedClientID func(c echo.Context) string
	// ClientPlatform is the client platform the middleware set ("" if none).
	ClientPlatform func(c echo.Context) string

	// The direct stream routes' (directstream.go). DirectStreams and VideoCore return the
	// module's players (nil: none).
	DirectStreams func() player.DirectStreams
	VideoCore     func() player.VideoCore
	// MediaConsumptionGuard answers 403 and returns an error when the request may not consume
	// media; MediaConsumptionDenied returns that error without answering (the stream's handler
	// writes it as plain text); StrictFilesystemPathGuard answers 403 and returns an error for a
	// path the strict mode refuses. nil: allowed.
	MediaConsumptionGuard     func(c echo.Context) error
	MediaConsumptionDenied    func(r *http.Request) error
	StrictFilesystemPathGuard func(c echo.Context, path string) error
	// LocalFiles returns the library's local files.
	LocalFiles func() ([]*localfile.LocalFile, error)
	// Network is the request's network, "lan", "tailnet" or "internet" (#100: a browser's
	// default quality; nil: "internet").
	Network func(c echo.Context) string
}

// Handler serves the playback module's routes.
type Handler struct {
	tracking *manualtracking.Tracking
	sessions *viewersessions.Service
	ports    Ports
	// playback are the browsers' playback sessions (#100; nil: their routes answer 404).
	playback *playbacksession.Service
	// conversionStatus is the video converter's status for the admin settings (nil: none).
	conversionStatus func() ConversionStatus
	// ocr is the OCR of image subtitles (#100 §5; nil: its routes answer 404).
	ocr *OCRPort
}

// NewHandler builds the handlers: the per-device manual tracking and the debrid stream start and
// cancel with their viewing slots.
func NewHandler(tracking *manualtracking.Tracking, sessions *viewersessions.Service, ports Ports) *Handler {
	return &Handler{tracking: tracking, sessions: sessions, ports: ports}
}

// Routes adds the playback module's routes: the per-device manual tracking (this file), the debrid
// stream routes (debrid.go) and the direct stream routes (directstream.go).
func (h *Handler) Routes(v1 *echo.Group) {
	v1.POST("/playback-manager/sync-current-progress", h.HandlePlaybackSyncCurrentProgress)
	v1.POST("/playback-manager/manual-tracking/start", h.HandlePlaybackStartManualTracking)
	v1.POST("/playback-manager/manual-tracking/cancel", h.HandlePlaybackCancelManualTracking)
	if h.sessions != nil {
		h.debridRoutes(v1)
	}
	h.directstreamRoutes(v1)
	h.playbackSessionRoutes(v1)
}

// requestNetwork is the request's network ("internet" without the port).
func (h *Handler) requestNetwork(c echo.Context) string {
	if h.ports.Network == nil {
		return "internet"
	}
	return h.ports.Network(c)
}

// requestClientID is the context's client id, else the one the client claims.
func (h *Handler) requestClientID(c echo.Context, claimed string) string {
	if h.ports.ClientID != nil {
		if id := h.ports.ClientID(c); id != "" {
			return id
		}
	}
	return strings.TrimSpace(claimed)
}

// device names the requesting device for "Now watching".
func (h *Handler) device(c echo.Context) string {
	platform := ""
	if h.ports.ClientPlatform != nil {
		platform = h.ports.ClientPlatform(c)
	}
	return sessions.DeviceLabel(platform, c.Request().Header.Get("User-Agent"))
}

// manualTrackingFeature is the name in the answer of the parked part of these routes.
const manualTrackingFeature = "Manual progress tracking"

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
	if mediaID, handled, err := h.tracking.Sync(c.Request().Context(), h.requestClientID(c, "")); handled {
		if err != nil {
			return httpx.Error(c, err)
		}
		return httpx.Data(c, mediaID)
	}
	if h.tracking.HasViewerSessions() {
		// Viewer sessions are on, so this is not the parked global tracking: this device simply
		// isn't tracking an episode (it never started one, or it already ended).
		return httpx.StatusError(c, http.StatusNotFound, errNothingTracked)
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
		return httpx.Error(c, err)
	}

	b.ClientId = h.requestClientID(c, b.ClientId)

	// Garceslab Anime phase 2: a client with a viewer session (it plays a debrid
	// link directly) gets its own tracking.
	if handled, err := h.tracking.Start(c.Request().Context(), b.ClientId, b.MediaId, b.EpisodeNumber, h.device(c)); handled {
		if err != nil {
			return httpx.Error(c, err)
		}
		return httpx.Data(c, true)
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

	if h.tracking.Cancel(h.requestClientID(c, ""), b.MediaId, b.EpisodeNumber) {
		return httpx.Data(c, true)
	}
	// Without viewer sessions this was the global manual tracking, which is parked.
	return parking.Respond(c, manualTrackingFeature)
}
