// Package catalog is what the server knows about anime and manga as titles: AniList's data, the
// episode metadata, the custom sources and the AniList cache (see README.md: refactor step S-17b
// moves them here in phases).
//
// This file wires the module (only internal/host imports it): New builds the use cases of
// application/ from what host passes in Deps. Other modules use it only through contracts/.
package catalog

import (
	"context"
	"seanime/internal/modules/catalog/application"
	"seanime/internal/modules/catalog/contracts"
	"seanime/internal/modules/catalog/contracts/platform"

	"github.com/labstack/echo/v4"
)

// Deps is what the module needs from internal/host.
type Deps struct {
	// ActivePlatform returns the AniList platform in use now; it is called on every request
	// (the platform changes with the AniList login). Today it reads core.App's
	// AnilistPlatformRef.
	ActivePlatform func() platform.Platform
}

// Module is the catalog module (a host.Module).
type Module struct {
	catalog *application.Catalog
}

// New builds the module from its Deps. Nothing runs until Start.
func New(deps Deps) *Module {
	return &Module{catalog: application.NewCatalog(deps.ActivePlatform)}
}

// Name is the module's name in logs.
func (m *Module) Name() string { return "catalog" }

// Routes adds nothing yet: the catalog's endpoints are still served by internal/handlers.
func (m *Module) Routes(*echo.Group) {}

// Start does nothing: the module has no background work of its own yet.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing (see Start).
func (m *Module) Stop(context.Context) error { return nil }

// Catalog is what other modules may use (internal/host passes it to them).
func (m *Module) Catalog() contracts.Catalog { return m.catalog }
