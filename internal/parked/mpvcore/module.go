// Package mpvcore is the skeleton of the mpv core, a parked feature: the mpv player embedded in
// the desktop app ("MpvPrism"), which direct streams could open in instead of the web player,
// with its InSight character panel. It is switched off: its route answers 501 feature_parked, and
// InSight returns ErrParked. README.md has what it did, the TODO list to bring it back and where
// the old code is (git tag before-parking).
//
// The video core (the web and TV player) is not part of it: direct streams always open there.
//
// Only internal/host imports this package: it lists the module so the route stays.
package mpvcore

import (
	"context"
	"seanime/internal/parked/mpvcore/contracts"
	"seanime/internal/parked/mpvcore/webapi"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Module is the parked mpv core (a host.Module).
type Module struct {
	api *webapi.Handler
}

// New builds the skeleton. It needs nothing: it does nothing.
func New() *Module { return &Module{api: webapi.NewHandler()} }

// Name is the module's name in logs.
func (m *Module) Name() string { return "mpvcore" }

// Routes adds the old route to the /api/v1 group; it answers 501 feature_parked.
func (m *Module) Routes(v1 *echo.Group) {
	v1.GET("/mpvcore/insight/character/:malId", m.api.HandleMpvCoreInSightGetCharacterDetails)
}

// Parked marks the module as a parked feature: internal/host logs "Module parked" for it.
func (m *Module) Parked() bool { return true }

// Start does nothing.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }

// InSight is the switched-off character lookup: every call returns ErrParked.
func (m *Module) InSight() contracts.InSight { return offInSight{} }

var errParked = parking.Error(webapi.Feature)

// offInSight is the switched-off InSight.
type offInSight struct{}

func (offInSight) GetCharacterInfo(context.Context, int) (*contracts.InSightCharacterDetails, error) {
	return nil, errParked
}
