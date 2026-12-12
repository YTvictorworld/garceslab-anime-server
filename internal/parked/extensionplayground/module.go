// Package extensionplayground is the skeleton of the extension playground, a parked feature: a page
// of the web where an extension developer ran the code of a manga, online streaming or anime
// torrent provider against real data. It is switched off: its route answers 501 feature_parked
// and Playground returns ErrParked. README.md has what it did, the TODO list to bring it back
// and where the old code is (git tag before-parking).
//
// Only internal/host imports this package: it lists the module so the route stays.
package extensionplayground

import (
	"context"
	"seanime/internal/parked/extensionplayground/contracts"
	"seanime/internal/parked/extensionplayground/webapi"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Module is the parked extension playground (a host.Module).
type Module struct {
	api *webapi.Handler
}

// New builds the skeleton. It needs nothing: it does nothing.
func New() *Module { return &Module{api: webapi.NewHandler()} }

// Name is the module's name in logs.
func (m *Module) Name() string { return "extensionplayground" }

// Routes adds the old route to the /api/v1 group; it answers 501 feature_parked.
func (m *Module) Routes(v1 *echo.Group) {
	v1.POST("/extensions/playground/run", m.api.HandleRunExtensionPlaygroundCode)
}

// Parked marks the module as a parked feature: internal/host logs "Module parked" for it.
func (m *Module) Parked() bool { return true }

// Start does nothing.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }

// Playground is the switched-off implementation: every call returns ErrParked.
func (m *Module) Playground() contracts.Playground { return off{} }

// off is the switched-off Playground.
type off struct{}

func (off) Run(context.Context, *contracts.RunPlaygroundCodeParams) (*contracts.RunPlaygroundCodeResponse, error) {
	return nil, parking.Error(webapi.Feature)
}
