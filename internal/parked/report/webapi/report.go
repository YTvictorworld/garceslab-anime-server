// Package webapi keeps the routes of the issue recorder, a parked feature (see ../README.md).
// Every route answers 501 with the code feature_parked. The handlers keep their names, @route
// comments and request bodies, so the generated API types of the web and the TV don't change.
package webapi

import (
	"encoding/json"
	"seanime/internal/parked/report/contracts"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Feature is the name in the answer of every route.
const Feature = "Issue reports"

// Handler serves the parked routes.
type Handler struct{}

// NewHandler returns the parked routes' handlers.
func NewHandler() *Handler { return &Handler{} }

// HandleSaveIssueReport
//
//	@summary saves the issue report in memory.
//	@route /api/v1/report/issue [POST]
//	@returns bool
func (h *Handler) HandleSaveIssueReport(c echo.Context) error {
	type body struct {
		Description         string                     `json:"description"`
		ClickLogs           []*contracts.ClickLog      `json:"clickLogs"`
		NetworkLogs         []*contracts.NetworkLog    `json:"networkLogs"`
		ReactQueryLogs      []*contracts.ReactQueryLog `json:"reactQueryLogs"`
		ConsoleLogs         []*contracts.ConsoleLog    `json:"consoleLogs"`
		NavigationLogs      []*contracts.NavigationLog `json:"navigationLogs"`
		Screenshots         []*contracts.Screenshot    `json:"screenshots"`
		WebSocketLogs       []*contracts.WebSocketLog  `json:"websocketLogs"`
		RRWebEvents         []json.RawMessage          `json:"rrwebEvents"`
		IsAnimeLibraryIssue bool                       `json:"isAnimeLibraryIssue"`
		ViewportWidth       int                        `json:"viewportWidth"`
		ViewportHeight      int                        `json:"viewportHeight"`
		RecordingDurationMs int64                      `json:"recordingDurationMs"`
	}
	return parking.Respond(c, Feature)
}

// HandleDownloadIssueReport
//
//	@summary generates and downloads the issue report file.
//	@route /api/v1/report/issue/download [GET]
//	@returns contracts.IssueReport
func (h *Handler) HandleDownloadIssueReport(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleDecompressIssueReport
//
//	@summary accepts a zip file, decompresses it and returns the issue report JSON.
//	@route /api/v1/report/issue/decompress [POST]
//	@returns contracts.IssueReport
func (h *Handler) HandleDecompressIssueReport(c echo.Context) error {
	return parking.Respond(c, Feature)
}
