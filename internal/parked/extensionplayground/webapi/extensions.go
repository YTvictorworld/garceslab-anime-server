// Package webapi keeps the route of the extension playground, a parked feature (see ../README.md).
// It answers 501 with the code feature_parked. The handler keeps its name, @route comment and
// request body, and the file is called extensions.go so the route stays in the web's
// API_ENDPOINTS.EXTENSIONS group (codegen lets a parked webapi join a legacy group).
package webapi

import (
	"seanime/internal/parked/extensionplayground/contracts"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Feature is the name in the answer of the route.
const Feature = "Extension playground"

// Handler serves the parked route.
type Handler struct{}

// NewHandler returns the parked route's handler.
func NewHandler() *Handler { return &Handler{} }

// HandleRunExtensionPlaygroundCode
//
//	@summary runs the code in the extension playground.
//	@desc Returns the logs
//	@route /api/v1/extensions/playground/run [POST]
//	@returns contracts.RunPlaygroundCodeResponse
func (h *Handler) HandleRunExtensionPlaygroundCode(c echo.Context) error {
	type body struct {
		Params *contracts.RunPlaygroundCodeParams `json:"params"`
	}
	return parking.Respond(c, Feature)
}
