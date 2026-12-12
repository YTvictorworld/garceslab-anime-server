// Package libraryexplorer is the skeleton of the library explorer, a parked feature: a page of the
// web that showed the library folders as a tree, with the anime each file was matched to. It is
// switched off: its routes answer 501 feature_parked and Explorer returns ErrParked. README.md
// has what it did, the TODO list to bring it back and where the old code is (git tag
// before-parking).
//
// Only internal/host imports this package: it lists the module so the routes stay.
package libraryexplorer

import (
	"context"
	"seanime/internal/parked/libraryexplorer/contracts"
	"seanime/internal/parked/libraryexplorer/webapi"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Module is the parked library explorer (a host.Module).
type Module struct {
	api *webapi.Handler
}

// New builds the skeleton. It needs nothing: it does nothing.
func New() *Module { return &Module{api: webapi.NewHandler()} }

// Name is the module's name in logs.
func (m *Module) Name() string { return "libraryexplorer" }

// Routes adds the old routes to the /api/v1 group; all of them answer 501 feature_parked.
func (m *Module) Routes(v1 *echo.Group) {
	g := v1.Group("/library/explorer")
	g.GET("/file-tree", m.api.HandleGetLibraryExplorerFileTree)
	g.POST("/file-tree/refresh", m.api.HandleRefreshLibraryExplorerFileTree)
	g.POST("/directory-children", m.api.HandleLoadLibraryExplorerDirectoryChildren)
}

// Parked marks the module as a parked feature: internal/host logs "Module parked" for it.
func (m *Module) Parked() bool { return true }

// Start does nothing.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }

// Explorer is the switched-off implementation: every call returns ErrParked.
func (m *Module) Explorer() contracts.Explorer { return off{} }

// off is the switched-off Explorer.
type off struct{}

func (off) FileTree(context.Context) (*contracts.FileTreeJSON, error) {
	return nil, parking.Error(webapi.Feature)
}
func (off) Refresh(context.Context) error { return parking.Error(webapi.Feature) }
func (off) LoadDirectoryChildren(context.Context, string) error {
	return parking.Error(webapi.Feature)
}
