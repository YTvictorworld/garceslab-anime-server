// Package security is the security module (refactor step S-19 (b)): the server password check
// and its failed-login limit, the features check, the client identity, the trusted local origin
// and strict mode boundaries, the guards of the privileged settings and actions, and the AniList
// login and logout routes, moved from internal/handlers. See README.md.
//
// This file wires the module (only internal/host imports it): New builds the checks from what
// host passes in Deps; host gives the checks to the route setup (the server-wide middleware) and,
// through Guards, to the other modules' routes.
package security

import (
	"context"
	"seanime/internal/modules/security/webapi"

	"github.com/labstack/echo/v4"
)

// Deps are what the module needs: the legacy app (an adapter over core.App) and the server
// status the login answers with.
type Deps = webapi.Deps

// App is the legacy app's port, for internal/host.
type App = webapi.App

// Guards is the module's checks as the other modules' routes and the route setup use them.
type Guards = webapi.Handler

// ErrGuardResponseWritten is the error a guard returns after it refused a request and answered.
var ErrGuardResponseWritten = webapi.ErrGuardResponseWritten

// Module is the security module. It has no background work of its own.
type Module struct {
	handler *webapi.Handler
}

// New builds the module.
func New(deps Deps) *Module {
	return &Module{handler: webapi.NewHandler(deps)}
}

// Name is the module's folder name.
func (m *Module) Name() string { return "security" }

// Routes adds the AniList login and logout routes to the /api/v1 group.
func (m *Module) Routes(v1 *echo.Group) { m.handler.Routes(v1) }

// Guards returns the module's checks.
func (m *Module) Guards() *Guards { return m.handler }

// Start does nothing.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }

// RequestClientID returns the client id the client identity middleware resolved ("" if none).
func RequestClientID(c echo.Context) string { return webapi.RequestClientID(c) }

// RequestPresentedClientID is the client id the request named itself ("" when it named none).
func RequestPresentedClientID(c echo.Context) string { return webapi.RequestPresentedClientID(c) }

// RequestClientPlatform returns the client platform the client identity middleware set.
func RequestClientPlatform(c echo.Context) string { return webapi.RequestClientPlatform(c) }

// RequestNetwork is the request's network ("lan", "tailnet" or "internet") from the client's
// address (plan #100: the default playback quality). It changes no access rule.
func RequestNetwork(c echo.Context) string { return string(webapi.RequestNetwork(c)) }
