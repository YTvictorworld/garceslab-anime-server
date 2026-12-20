// Package settings is the settings module (refactor step S-19 (b)): the routes of the app settings
// (read, save, change one field, the first setup, the media player and auto-downloader sections)
// and of the theme, moved from internal/handlers. See README.md.
//
// This file wires the module (only internal/host imports it): New builds its routes from what
// host passes in Deps.
package settings

import (
	"context"
	"seanime/internal/modules/settings/webapi"

	"github.com/labstack/echo/v4"
)

// Deps are what the module's routes need: the legacy app (an adapter over core.App), the
// security module's checks, the profiles module's hooks and the server status.
type Deps = webapi.Deps

// The ports of Deps, for internal/host.
type (
	App          = webapi.App
	Security     = webapi.Security
	ProfileHooks = webapi.ProfileHooks
)

// Module is the settings module. It has no background work of its own (the first setup's saves
// run in the legacy app's tracked background work, as before).
type Module struct {
	handler *webapi.Handler
}

// New builds the module.
func New(deps Deps) *Module {
	return &Module{handler: webapi.NewHandler(deps)}
}

// Name is the module's folder name.
func (m *Module) Name() string { return "settings" }

// Routes adds the settings and theme routes to the /api/v1 group.
func (m *Module) Routes(v1 *echo.Group) { m.handler.Routes(v1) }

// Start does nothing.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }
