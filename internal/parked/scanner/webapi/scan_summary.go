package webapi

import (
	"seanime/internal/parked/scanner/contracts/summary"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// The route returned scan summaries (see its @returns), kept so codegen and the generated types
// don't change.
var _ *summary.ScanSummaryItem

// HandleGetScanSummaries
//
//	@summary returns the latest scan summaries.
//	@route /api/v1/library/scan-summaries [GET]
//	@returns []summary.ScanSummaryItem
func (h *Handler) HandleGetScanSummaries(c echo.Context) error {
	return parking.Respond(c, Feature)
}
