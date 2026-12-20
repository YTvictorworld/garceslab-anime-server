package handlers

// Refactor step S-19 (b): the bridges between the modules' routes and the legacy handlers that
// haven't moved yet. internal/host passes them as the modules' ports, and passes the legacy
// handlers what they need from the modules (ModuleRoutes); each one goes away when the code it
// calls moves into its module.

import (
	"github.com/labstack/echo/v4"
)

// Security is what the route setup uses of the security module (its server-wide middleware);
// internal/host passes the module's checks (ModuleRoutes.Security).
type Security interface {
	// The server-wide middleware, in the order the route setup uses them.
	TrustedLocalRequestMiddleware(next echo.HandlerFunc) echo.HandlerFunc
	CORS() echo.MiddlewareFunc
	ClientIdentityMiddleware(next echo.HandlerFunc) echo.HandlerFunc
	OptionalAuthMiddleware(next echo.HandlerFunc) echo.HandlerFunc
	FeaturesMiddleware(next echo.HandlerFunc) echo.HandlerFunc
}
