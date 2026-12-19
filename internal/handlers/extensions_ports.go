package handlers

import (
	"seanime/internal/core"

	"github.com/labstack/echo/v4"
)

// The legacy checks the extensions module's routes use (refactor step S-18b moved the extension
// routes to internal/modules/extensions/webapi); internal/host passes them as the module's ports.

// PrivilegedExtensionManagementGuard is the check of the routes that install, change or run
// extensions: it answers 403 and returns an error when the request has neither the server password
// nor a trusted local origin.
func PrivilegedExtensionManagementGuard(app *core.App) func(c echo.Context) error {
	h := &Handler{App: app}
	return h.guardPrivilegedExtensionManagement
}

// ContextClientID returns the request's client id: the one the client identity middleware
// resolved, else the client id cookie ("" without either).
func ContextClientID(c echo.Context) string { return getContextClientId(c) }
