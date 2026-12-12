// Package offline is the skeleton of offline mode, a parked feature: the server kept chosen anime
// and manga (list entries, metadata, images, chapters) so they could be browsed without internet,
// and sent the progress made offline to AniList later. It is switched off: its routes answer 501
// feature_parked and OfflineMode returns ErrParked. Its database (<data dir>/offline/local.db)
// stays, in models/. README.md has what it did, the TODO list to bring it back and where the old
// code is (git tag before-parking).
//
// Only internal/host imports this package: it lists the module so the routes stay.
package offline

import (
	"context"
	"seanime/internal/parked/offline/contracts"
	"seanime/internal/parked/offline/webapi"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Module is the parked offline mode (a host.Module).
type Module struct {
	api *webapi.Handler
}

// New builds the skeleton. It needs nothing: it does nothing.
func New() *Module { return &Module{api: webapi.NewHandler()} }

// Name is the module's name in logs.
func (m *Module) Name() string { return "offline" }

// Routes adds the old routes to the /api/v1 group; all of them answer 501 feature_parked.
func (m *Module) Routes(v1 *echo.Group) {
	g := v1.Group("/local")
	g.GET("/track", m.api.HandleLocalGetTrackedMediaItems)
	g.POST("/track", m.api.HandleLocalAddTrackedMedia)
	g.DELETE("/track", m.api.HandleLocalRemoveTrackedMedia)
	g.GET("/track/:id/:type", m.api.HandleLocalGetIsMediaTracked)
	g.POST("/local", m.api.HandleLocalSyncData)
	g.GET("/queue", m.api.HandleLocalGetSyncQueueState)
	g.POST("/anilist", m.api.HandleLocalSyncAnilistData)
	g.POST("/updated", m.api.HandleLocalSetHasLocalChanges)
	g.GET("/updated", m.api.HandleLocalGetHasLocalChanges)
	g.GET("/storage/size", m.api.HandleLocalGetLocalStorageSize)
	g.POST("/sync-simulated-to-anilist", m.api.HandleLocalSyncSimulatedDataToAnilist)
	g.POST("/offline", m.api.HandleSetOfflineMode)
}

// Parked marks the module as a parked feature: internal/host logs "Module parked" for it.
func (m *Module) Parked() bool { return true }

// Start does nothing.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }

// OfflineMode is the switched-off implementation: every call returns ErrParked.
func (m *Module) OfflineMode() contracts.OfflineMode { return off{} }

var errParked = parking.Error(webapi.Feature)

// off is the switched-off OfflineMode.
type off struct{}

func (off) SetOffline(context.Context, bool) error { return errParked }
func (off) TrackedMedia(context.Context) ([]*contracts.TrackedMediaItem, error) {
	return nil, errParked
}
func (off) Track(context.Context, int, string) error                  { return errParked }
func (off) Untrack(context.Context, int, string) error                { return errParked }
func (off) Synchronize(context.Context) error                         { return errParked }
func (off) QueueState(context.Context) (*contracts.QueueState, error) { return nil, errParked }
func (off) SendChangesToAnilist(context.Context) error                { return errParked }
