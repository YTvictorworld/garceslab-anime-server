// Package autodownloader is the skeleton of the auto-downloader, a parked feature: checking torrent
// providers on a timer for new episodes of the anime that have a rule, and sending the best torrent
// to a torrent client or debrid service (or queueing it). It is switched off: its routes answer 501
// feature_parked and AutoDownloader returns ErrParked. Its tables stay, in models/. Its settings
// (models.AutoDownloaderSettings) still load and save with the app settings, and do nothing.
// README.md has what it did, the TODO list to bring it back and where the old code is (git tag
// before-parking).
//
// Only internal/host imports this package: it lists the module and registers the models.
package autodownloader

import (
	"context"
	"seanime/internal/parked/autodownloader/contracts"
	"seanime/internal/parked/autodownloader/webapi"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Module is the parked auto-downloader (a host.Module).
type Module struct {
	api *webapi.Handler
}

// New builds the skeleton. It needs nothing: it does nothing.
func New() *Module { return &Module{api: webapi.NewHandler()} }

// Name is the module's name in logs.
func (m *Module) Name() string { return "autodownloader" }

// Routes adds the old routes to the /api/v1 group; all of them answer 501 feature_parked.
func (m *Module) Routes(v1 *echo.Group) {
	v1.POST("/auto-downloader/run", m.api.HandleRunAutoDownloader)
	v1.POST("/auto-downloader/run/simulation", m.api.HandleRunAutoDownloaderSimulation)
	v1.GET("/auto-downloader/rule/:id", m.api.HandleGetAutoDownloaderRule)
	v1.GET("/auto-downloader/rule/anime/:id", m.api.HandleGetAutoDownloaderRulesByAnime)
	v1.GET("/auto-downloader/rules", m.api.HandleGetAutoDownloaderRules)
	v1.POST("/auto-downloader/rule", m.api.HandleCreateAutoDownloaderRule)
	v1.PATCH("/auto-downloader/rule", m.api.HandleUpdateAutoDownloaderRule)
	v1.DELETE("/auto-downloader/rule/:id", m.api.HandleDeleteAutoDownloaderRule)

	v1.GET("/auto-downloader/items", m.api.HandleGetAutoDownloaderItems)
	v1.DELETE("/auto-downloader/item", m.api.HandleDeleteAutoDownloaderItem)

	v1.GET("/auto-downloader/profiles", m.api.HandleGetAutoDownloaderProfiles)
	v1.GET("/auto-downloader/profile/:id", m.api.HandleGetAutoDownloaderProfile)
	v1.POST("/auto-downloader/profile", m.api.HandleCreateAutoDownloaderProfile)
	v1.PATCH("/auto-downloader/profile", m.api.HandleUpdateAutoDownloaderProfile)
	v1.DELETE("/auto-downloader/profile/:id", m.api.HandleDeleteAutoDownloaderProfile)
}

// Parked marks the module as a parked feature: internal/host logs "Module parked" for it.
func (m *Module) Parked() bool { return true }

// Start does nothing.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }

// AutoDownloader is the switched-off implementation: every call returns ErrParked.
func (m *Module) AutoDownloader() contracts.AutoDownloader { return off{} }

var errParked = parking.Error(webapi.Feature)

// off is the switched-off AutoDownloader.
type off struct{}

func (off) Run(context.Context) error { return errParked }
func (off) Simulate(context.Context, ...uint) ([]*contracts.SimulationResult, error) {
	return nil, errParked
}
