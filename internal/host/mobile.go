package host

import (
	"seanime/internal/core"
	"seanime/internal/handlers"

	"github.com/labstack/echo/v4"
)

// The mobile server (mobile/) builds core.App and its routes itself, without run.go or the other
// modules. Before the playback module (refactor step S-15) core always built the players and the
// debrid client, and the legacy handlers always served the per-device manual tracking routes, so
// mobile gets the playback module the same way the normal server does: these two functions are
// its wiring for mobile.

// MobileConfigOptions are core's options for the mobile server: its flags and the playback and
// extensions modules' constructors (newPlayback and newExtensions, as in run.go).
func MobileConfigOptions(flags core.SeanimeFlags) *core.ConfigOptions {
	return &core.ConfigOptions{
		Flags:         flags,
		NewPlayback:   newPlayback,
		NewExtensions: newExtensions,
	}
}

// MobileModuleRoutes are the modules' routes the mobile server mounts: the playback module's
// (the per-device manual tracking) and the extensions module's (the extension routes, refactor
// step S-18b), with the same ports as in the normal server (playbackPorts, extensionsPorts).
func MobileModuleRoutes(app *core.App) handlers.ModuleRoutes {
	var routes []func(v1 *echo.Group)
	if m := playbackModuleOf(app); m != nil {
		m.SetPorts(playbackPorts(app))
		routes = append(routes, m.Routes)
	}
	if m := extensionsModuleOf(app); m != nil {
		m.SetPorts(extensionsPorts(app))
		routes = append(routes, m.Routes)
	}
	if len(routes) == 0 {
		return handlers.ModuleRoutes{}
	}
	return handlers.ModuleRoutes{V1: func(v1 *echo.Group) {
		for _, add := range routes {
			add(v1)
		}
	}}
}
