// Package webapi keeps the routes of offline mode, a parked feature (see ../README.md). Every route
// answers 501 with the code feature_parked. The handlers keep their names, @route comments and
// request bodies, and the file keeps the name local.go, so the generated API types of the web and
// the TV (API_ENDPOINTS.LOCAL) don't change.
package webapi

import (
	"seanime/internal/parked/offline/contracts"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Feature is the name in the answer of every route.
const Feature = "Offline mode"

// Handler serves the parked routes.
type Handler struct{}

// NewHandler returns the parked routes' handlers.
func NewHandler() *Handler { return &Handler{} }

// The routes return these types (see their @returns), kept so codegen and the generated types
// don't change.
var (
	_ *contracts.TrackedMediaItem
	_ *contracts.QueueState
)

// HandleSetOfflineMode
//
//	@summary sets the offline mode.
//	@desc Returns true if the offline mode is active, false otherwise.
//	@route /api/v1/local/offline [POST]
//	@returns bool
func (h *Handler) HandleSetOfflineMode(c echo.Context) error {
	type body struct {
		Enabled bool `json:"enabled"`
	}
	return parking.Respond(c, Feature)
}

// HandleLocalGetTrackedMediaItems
//
//	@summary gets all tracked media.
//	@route /api/v1/local/track [GET]
//	@returns []contracts.TrackedMediaItem
func (h *Handler) HandleLocalGetTrackedMediaItems(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleLocalAddTrackedMedia
//
//	@summary adds one or multiple media to be tracked for offline sync.
//	@route /api/v1/local/track [POST]
//	@returns bool
func (h *Handler) HandleLocalAddTrackedMedia(c echo.Context) error {
	type body struct {
		Media []struct {
			MediaId int    `json:"mediaId"`
			Type    string `json:"type"`
		} `json:"media"`
	}
	return parking.Respond(c, Feature)
}

// HandleLocalRemoveTrackedMedia
//
//	@summary remove media from being tracked for offline sync.
//	@desc This will remove anime from being tracked for offline sync and delete any associated data.
//	@route /api/v1/local/track [DELETE]
//	@returns bool
func (h *Handler) HandleLocalRemoveTrackedMedia(c echo.Context) error {
	type body struct {
		MediaId int    `json:"mediaId"`
		Type    string `json:"type"`
	}
	return parking.Respond(c, Feature)
}

// HandleLocalGetIsMediaTracked
//
//	@summary checks if media is being tracked for offline sync.
//	@route /api/v1/local/track/{id}/{type} [GET]
//	@param id - int - true - "AniList anime media ID"
//	@param type - string - true - "Type of media (anime/manga)"
//	@returns bool
func (h *Handler) HandleLocalGetIsMediaTracked(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleLocalSyncData
//
//	@summary syncs local data with AniList.
//	@route /api/v1/local/local [POST]
//	@returns bool
func (h *Handler) HandleLocalSyncData(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleLocalGetSyncQueueState
//
//	@summary gets the current sync queue state.
//	@desc This will return the list of media that are currently queued for syncing.
//	@route /api/v1/local/queue [GET]
//	@returns contracts.QueueState
func (h *Handler) HandleLocalGetSyncQueueState(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleLocalSyncAnilistData
//
//	@summary syncs AniList data with local.
//	@route /api/v1/local/anilist [POST]
//	@returns bool
func (h *Handler) HandleLocalSyncAnilistData(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleLocalSetHasLocalChanges
//
//	@summary sets the flag to determine if there are local changes that need to be synced with AniList.
//	@route /api/v1/local/updated [POST]
//	@returns bool
func (h *Handler) HandleLocalSetHasLocalChanges(c echo.Context) error {
	type body struct {
		Updated bool `json:"updated"`
	}
	return parking.Respond(c, Feature)
}

// HandleLocalGetHasLocalChanges
//
//	@summary gets the flag to determine if there are local changes that need to be synced with AniList.
//	@route /api/v1/local/updated [GET]
//	@returns bool
func (h *Handler) HandleLocalGetHasLocalChanges(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleLocalGetLocalStorageSize
//
//	@summary gets the size of the local storage in a human-readable format.
//	@route /api/v1/local/storage/size [GET]
//	@returns string
func (h *Handler) HandleLocalGetLocalStorageSize(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleLocalSyncSimulatedDataToAnilist
//
//	@summary syncs the simulated data to AniList.
//	@route /api/v1/local/sync-simulated-to-anilist [POST]
//	@returns bool
func (h *Handler) HandleLocalSyncSimulatedDataToAnilist(c echo.Context) error {
	return parking.Respond(c, Feature)
}
