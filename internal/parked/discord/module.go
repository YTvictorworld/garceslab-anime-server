// Package discord is the skeleton of Discord rich presence, a parked feature: it showed what the
// user watched or read as their Discord status. It is switched off: its routes answer 501
// feature_parked and Presence returns ErrParked. README.md has what it did, the TODO list to
// bring it back and where the old code is (git tag before-parking).
//
// Only internal/host imports this package: it lists the module so the routes stay.
package discord

import (
	"context"
	"seanime/internal/database/models"
	"seanime/internal/parked/discord/contracts"
	"seanime/internal/parked/discord/webapi"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Module is the parked Discord rich presence (a host.Module).
type Module struct {
	api *webapi.Handler
}

// New builds the skeleton. It needs nothing: it does nothing.
func New() *Module { return &Module{api: webapi.NewHandler()} }

// Name is the module's name in logs.
func (m *Module) Name() string { return "discord" }

// Routes adds the old routes to the /api/v1 group; all of them answer 501 feature_parked.
func (m *Module) Routes(v1 *echo.Group) {
	g := v1.Group("/discord")
	g.POST("/presence/manga", m.api.HandleSetDiscordMangaActivity)
	g.POST("/presence/legacy-anime", m.api.HandleSetDiscordLegacyAnimeActivity)
	g.POST("/presence/anime", m.api.HandleSetDiscordAnimeActivityWithProgress)
	g.POST("/presence/anime-update", m.api.HandleUpdateDiscordAnimeActivityWithProgress)
	g.POST("/presence/cancel", m.api.HandleCancelDiscordActivity)
}

// Parked marks the module as a parked feature: internal/host logs "Module parked" for it.
func (m *Module) Parked() bool { return true }

// Start does nothing.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }

// Presence is the switched-off implementation: every call returns ErrParked.
func (m *Module) Presence() contracts.Presence { return off{} }

var errParked = parking.Error(webapi.Feature)

// off is the switched-off Presence.
type off struct{}

func (off) SetAnimeActivity(*contracts.AnimeActivity) error             { return errParked }
func (off) UpdateAnimeActivity(int, int, bool) error                    { return errParked }
func (off) LegacySetAnimeActivity(*contracts.LegacyAnimeActivity) error { return errParked }
func (off) SetMangaActivity(*contracts.MangaActivity) error             { return errParked }
func (off) SetCustomActivity(*contracts.CustomActivity) error           { return errParked }
func (off) Close() error                                                { return errParked }
func (off) SetSettings(*models.DiscordSettings) error                   { return errParked }
func (off) SetUsername(string) error                                    { return errParked }
