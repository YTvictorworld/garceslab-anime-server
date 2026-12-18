// Package webapi keeps the route of the mpv core, a parked feature (see ../README.md). It answers
// 501 with the code feature_parked. The handler keeps its name, @route comment and file name
// (mpvcore.go), so the generated API types of the web (API_ENDPOINTS.MPVCORE) don't change.
package webapi

import (
	"seanime/internal/parked/mpvcore/contracts"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// The route returns this type (see its @returns), kept so codegen and the generated types don't
// change.
var _ *contracts.InSightCharacterDetails

// Feature is the name in the answer of the route.
const Feature = "MpvCore"

// Handler serves the parked route.
type Handler struct{}

// NewHandler returns the parked route's handler.
func NewHandler() *Handler { return &Handler{} }

// HandleMpvCoreInSightGetCharacterDetails
//
//	@summary returns the character details for MpvCore InSight.
//	@param malId - int - true - "The MAL character ID"
//	@returns contracts.InSightCharacterDetails
//	@route /api/v1/mpvcore/insight/character/{malId} [GET]
func (h *Handler) HandleMpvCoreInSightGetCharacterDetails(c echo.Context) error {
	return parking.Respond(c, Feature)
}
