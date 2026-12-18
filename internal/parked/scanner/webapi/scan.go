// Package webapi keeps the routes of the local library scanner, a parked feature (see
// ../README.md). Every route answers 501 with the code feature_parked. The handlers keep their
// names, file names, @route comments and request bodies, so the generated API types of the web
// and the TV don't change.
package webapi

import (
	"seanime/internal/releases/localfile"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Feature is the name in the answer of every route.
const Feature = "Local library scanner"

// Handler serves the parked routes.
type Handler struct{}

// NewHandler returns the parked routes' handlers.
func NewHandler() *Handler { return &Handler{} }

// The scan and manual match routes returned local files (see their @returns), kept so codegen
// and the generated types don't change.
var _ *localfile.LocalFile

// HandleScanLocalFiles
//
//	@summary scans the user's library.
//	@desc This will scan the user's library.
//	@desc The response is ignored, the client should re-fetch the library after this.
//	@route /api/v1/library/scan [POST]
//	@returns []localfile.LocalFile
func (h *Handler) HandleScanLocalFiles(c echo.Context) error {
	type body struct {
		Enhanced                   bool `json:"enhanced"`
		EnhanceWithOfflineDatabase bool `json:"enhanceWithOfflineDatabase"`
		SkipLockedFiles            bool `json:"skipLockedFiles"`
		SkipIgnoredFiles           bool `json:"skipIgnoredFiles"`
	}
	return parking.Respond(c, Feature)
}
