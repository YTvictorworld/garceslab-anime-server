// Package system is the system module (refactor step S-19 (b)): the server status, the logs and
// the memory profiles, the app updates and announcements, the API docs, the video proxy and the
// event websocket, moved from internal/handlers, and the server's features that can be switched
// off (contracts/features, moved from internal/core). See README.md.
//
// This file wires the module (only internal/host imports it): New builds its routes from what
// host passes in Deps. Other code uses the module only through contracts/.
package system

import (
	"context"
	"seanime/internal/modules/system/webapi"

	"github.com/labstack/echo/v4"
)

// Deps are what the module's routes need: the legacy app (an adapter over core.App), the
// security module's request checks, the profiles module's hooks and the handler of the events
// the clients send over the websocket.
type Deps = webapi.Deps

// The ports of Deps, for internal/host.
type (
	App          = webapi.App
	Security     = webapi.Security
	ProfileHooks = webapi.ProfileHooks
)

// Module is the system module. It has no background work of its own.
type Module struct {
	handler *webapi.Handler
}

// New builds the module.
func New(deps Deps) *Module {
	return &Module{handler: webapi.NewHandler(deps)}
}

// Name is the module's folder name.
func (m *Module) Name() string { return "system" }

// Routes adds the system routes to the /api/v1 group.
func (m *Module) Routes(v1 *echo.Group) { m.handler.Routes(v1) }

// Events is the handler of the event websocket (/events), which internal/host mounts outside
// /api/v1, behind the profiles middleware.
func (m *Module) Events(c echo.Context) error { return m.handler.Events(c) }

// Status returns the server status of the request (what GET /status answers), for the routes of
// other modules that answer with it.
func (m *Module) Status(c echo.Context) any { return m.handler.Status(c) }

// Start does nothing.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }
