// Package torrentclients is the skeleton of the torrent clients, a parked feature: sending torrents
// to qBittorrent, Transmission or Seanime's built-in torrent client, listing and controlling what
// they download. It is switched off: its routes answer 501 feature_parked and TorrentClients
// returns ErrParked. Its table stays, in models/. Debrid downloads and torrent streaming are not
// part of it. README.md has what it did, the TODO list to bring it back and where the old code is
// (git tag before-parking).
//
// Only internal/host imports this package: it lists the module and registers the models.
package torrentclients

import (
	"context"
	"seanime/internal/parked/torrentclients/contracts"
	"seanime/internal/parked/torrentclients/webapi"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Module is the parked torrent clients (a host.Module).
type Module struct {
	api *webapi.Handler
}

// New builds the skeleton. It needs nothing: it does nothing.
func New() *Module { return &Module{api: webapi.NewHandler()} }

// Name is the module's name in logs.
func (m *Module) Name() string { return "torrentclients" }

// Routes adds the old routes to the /api/v1 group; all of them answer 501 feature_parked.
func (m *Module) Routes(v1 *echo.Group) {
	v1.POST("/torrent-client/download", m.api.HandleTorrentClientDownload)
	v1.GET("/torrent-client/list", m.api.HandleGetActiveTorrentList)
	v1.GET("/torrent-client/details", m.api.HandleGetBuiltInTorrentDetails)
	v1.POST("/torrent-client/action", m.api.HandleTorrentClientAction)
	v1.POST("/torrent-client/get-files", m.api.HandleTorrentClientGetFiles)
	v1.POST("/torrent-client/rule-magnet", m.api.HandleTorrentClientAddMagnetFromRule)
}

// Parked marks the module as a parked feature: internal/host logs "Module parked" for it.
func (m *Module) Parked() bool { return true }

// Start does nothing.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }

// TorrentClients is the switched-off implementation: every call returns ErrParked.
func (m *Module) TorrentClients() contracts.TorrentClients { return off{} }

var errParked = parking.Error(webapi.Feature)

// off is the switched-off TorrentClients.
type off struct{}

func (off) ActiveTorrents(context.Context, *string, string) ([]*contracts.Torrent, error) {
	return nil, errParked
}
func (off) AddMagnets(context.Context, []string, string) error { return errParked }
func (off) Files(context.Context, string) ([]string, error)    { return nil, errParked }
