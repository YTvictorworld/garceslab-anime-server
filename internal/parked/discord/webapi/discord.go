// Package webapi keeps the routes of Discord rich presence, a parked feature (see ../README.md).
// Every route answers 501 with the code feature_parked. The handlers keep their names, @route
// comments and request bodies, so the generated API types of the web and the TV don't change.
package webapi

import (
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Feature is the name in the answer of every route.
const Feature = "Discord rich presence"

// Handler serves the parked routes.
type Handler struct{}

// NewHandler returns the parked routes' handlers.
func NewHandler() *Handler { return &Handler{} }

// HandleSetDiscordMangaActivity
//
//	@summary sets manga activity for discord rich presence.
//	@route /api/v1/discord/presence/manga [POST]
//	@returns bool
func (h *Handler) HandleSetDiscordMangaActivity(c echo.Context) error {
	type body struct {
		MediaId int    `json:"mediaId"`
		Title   string `json:"title"`
		Image   string `json:"image"`
		Chapter string `json:"chapter"`
	}
	return parking.Respond(c, Feature)
}

// HandleSetDiscordLegacyAnimeActivity
//
//	@summary sets anime activity for discord rich presence.
//	@route /api/v1/discord/presence/legacy-anime [POST]
//	@returns bool
func (h *Handler) HandleSetDiscordLegacyAnimeActivity(c echo.Context) error {
	type body struct {
		MediaId       int    `json:"mediaId"`
		Title         string `json:"title"`
		Image         string `json:"image"`
		IsMovie       bool   `json:"isMovie"`
		EpisodeNumber int    `json:"episodeNumber"`
	}
	return parking.Respond(c, Feature)
}

// HandleSetDiscordAnimeActivityWithProgress
//
//	@summary sets anime activity for discord rich presence with progress.
//	@route /api/v1/discord/presence/anime [POST]
//	@returns bool
func (h *Handler) HandleSetDiscordAnimeActivityWithProgress(c echo.Context) error {
	type body struct {
		MediaId             int     `json:"mediaId"`
		Title               string  `json:"title"`
		Image               string  `json:"image"`
		IsMovie             bool    `json:"isMovie"`
		EpisodeNumber       int     `json:"episodeNumber"`
		Progress            int     `json:"progress"`
		Duration            int     `json:"duration"`
		TotalEpisodes       *int    `json:"totalEpisodes,omitempty"`
		CurrentEpisodeCount *int    `json:"currentEpisodeCount,omitempty"`
		EpisodeTitle        *string `json:"episodeTitle,omitempty"`
	}
	return parking.Respond(c, Feature)
}

// HandleUpdateDiscordAnimeActivityWithProgress
//
//	@summary updates the anime activity for discord rich presence with progress.
//	@route /api/v1/discord/presence/anime-update [POST]
//	@returns bool
func (h *Handler) HandleUpdateDiscordAnimeActivityWithProgress(c echo.Context) error {
	type body struct {
		Progress int  `json:"progress"`
		Duration int  `json:"duration"`
		Paused   bool `json:"paused"`
	}
	return parking.Respond(c, Feature)
}

// HandleCancelDiscordActivity
//
//	@summary cancels the current discord rich presence activity.
//	@route /api/v1/discord/presence/cancel [POST]
//	@returns bool
func (h *Handler) HandleCancelDiscordActivity(c echo.Context) error {
	return parking.Respond(c, Feature)
}
