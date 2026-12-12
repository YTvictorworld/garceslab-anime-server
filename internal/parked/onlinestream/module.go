// Package onlinestream is the skeleton of online streaming, a parked feature: playing an anime from
// a streaming website found by an online streaming provider extension. It is switched off: its
// routes answer 501 feature_parked (two of them an empty result, see webapi) and OnlineStreaming
// returns ErrParked. Its table stays, in models/. README.md has what it did, the TODO list to bring
// it back and where the old code is (git tag before-parking).
//
// Only internal/host imports this package: it lists the module and registers the models.
package onlinestream

import (
	"context"
	"seanime/internal/parked/onlinestream/contracts"
	"seanime/internal/parked/onlinestream/webapi"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Module is the parked online streaming (a host.Module).
type Module struct {
	api *webapi.Handler
}

// New builds the skeleton. It needs nothing: it does nothing.
func New() *Module { return &Module{api: webapi.NewHandler()} }

// Name is the module's name in logs.
func (m *Module) Name() string { return "onlinestream" }

// Routes adds the old routes to the /api/v1 group.
func (m *Module) Routes(v1 *echo.Group) {
	v1.POST("/onlinestream/episode-source", m.api.HandleGetOnlineStreamEpisodeSource)
	v1.POST("/onlinestream/episode-list", m.api.HandleGetOnlineStreamEpisodeList)
	v1.DELETE("/onlinestream/cache", m.api.HandleOnlineStreamEmptyCache)
	v1.POST("/onlinestream/search", m.api.HandleOnlinestreamManualSearch)
	v1.POST("/onlinestream/manual-mapping", m.api.HandleOnlinestreamManualMapping)
	v1.POST("/onlinestream/get-mapping", m.api.HandleGetOnlinestreamMapping)
	v1.POST("/onlinestream/remove-mapping", m.api.HandleRemoveOnlinestreamMapping)
}

// Parked marks the module as a parked feature: internal/host logs "Module parked" for it.
func (m *Module) Parked() bool { return true }

// Start does nothing.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }

// OnlineStreaming is the switched-off implementation: every call returns ErrParked.
func (m *Module) OnlineStreaming() contracts.OnlineStreaming { return off{} }

var errParked = parking.Error(webapi.Feature)

// off is the switched-off OnlineStreaming.
type off struct{}

func (off) EpisodeList(context.Context, int, string, bool) (*contracts.EpisodeListResponse, error) {
	return nil, errParked
}
func (off) EpisodeSource(context.Context, int, string, int, bool) (*contracts.EpisodeSource, error) {
	return nil, errParked
}
func (off) Mapping(context.Context, string, int) (contracts.MappingResponse, error) {
	return contracts.MappingResponse{}, errParked
}
