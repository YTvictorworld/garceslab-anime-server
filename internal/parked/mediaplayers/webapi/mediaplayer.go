// Package webapi keeps the routes of the desktop media players and of the desktop playback
// manager, a parked feature (see ../README.md). Every route answers 501 with the code
// feature_parked. The handlers keep their names, @route comments and request bodies, and the
// files keep the names mediaplayer.go and playback_manager.go, so the generated API types of the
// web and the TV (API_ENDPOINTS.MEDIAPLAYER and API_ENDPOINTS.PLAYBACK_MANAGER) don't change.
package webapi

import (
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Feature is the name in the answer of every route.
const Feature = "Desktop media players"

// Handler serves the parked routes.
type Handler struct{}

// NewHandler returns the parked routes' handlers.
func NewHandler() *Handler { return &Handler{} }

// HandleStartDefaultMediaPlayer
//
//	@summary launches the default media player (vlc or mpc-hc).
//	@route /api/v1/media-player/start [POST]
//	@returns bool
func (h *Handler) HandleStartDefaultMediaPlayer(c echo.Context) error {
	return parking.Respond(c, Feature)
}
