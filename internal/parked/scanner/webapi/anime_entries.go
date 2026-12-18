package webapi

import (
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// HandleAnimeEntryManualMatch
//
//	@summary matches un-matched local files in the given directory to the given media.
//	@desc It is used by the "Resolve unmatched media" feature to manually match local files to a specific media entry.
//	@desc Matching involves the use of scanner.FileHydrator. It will also lock the files.
//	@desc The response is not used in the frontend. The client should just refetch the entire library collection.
//	@route /api/v1/library/anime-entry/manual-match [POST]
//	@returns []localfile.LocalFile
func (h *Handler) HandleAnimeEntryManualMatch(c echo.Context) error {
	type body struct {
		Paths   []string `json:"paths"`
		MediaId int      `json:"mediaId"`
	}
	return parking.Respond(c, Feature)
}
