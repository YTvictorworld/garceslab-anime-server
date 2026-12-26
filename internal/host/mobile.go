package host

import (
	"embed"
	"seanime/internal/core"

	"github.com/labstack/echo/v4"
)

// The mobile server (mobile/) builds its app and routes with the functions in this file, without
// run.go or the other modules. Before the playback module (refactor step S-15) core always built
// the players and the debrid client, and the legacy handlers always served the per-device manual
// tracking routes, so mobile gets the playback module the same way the normal server does:
// MobileConfigOptions and mobileModuleRoutes are its wiring for mobile. Since S-19 mobile/ calls
// only this package (NewMobileApp, NewMobileEchoApp, InitMobileRoutes, RunMobileEchoServer), not
// internal/core.

// MobileConfigOptions are core's options for the mobile server: its flags and the playback and
// extensions modules' constructors (newPlayback and newExtensions, as in run.go).
func MobileConfigOptions(flags core.SeanimeFlags) *core.ConfigOptions {
	return &core.ConfigOptions{
		Flags: flags,
		// seanime.db without the debrid module's own table and the parked features' tables, as
		// the mobile server always opened it.
		OpenDatabase:  openSeanimeDB(nil),
		NewPlayback:   newPlayback,
		NewExtensions: newExtensions,
	}
}

// mobileModuleRoutes are the modules' routes the mobile server mounts: the routes that moved from
// internal/handlers into modules (refactor step S-19 (b), newWebModules), the playback module's
// (the per-device manual tracking) and the extensions module's (the extension routes, refactor
// step S-18b), with the same ports as in the normal server (playbackPorts, extensionsPorts).
func mobileModuleRoutes(app *core.App) routeModules {
	// The modules whose routes moved from internal/handlers (refactor step S-19 (b)) first, as in
	// the normal server.
	web := newWebModules(app)
	var routes []func(v1 *echo.Group)
	for _, m := range web.list() {
		routes = append(routes, m.Routes)
	}
	routes = append(routes, web.webRoutes)
	if m := playbackModuleOf(app); m != nil {
		m.SetPorts(playbackPorts(app, web.guards(), nil))
		if g := web.guards(); g != nil {
			g.SetPlaybackLinkCheck(m.PlaybackLinkAllowed)
		}
		routes = append(routes, m.Routes)
	}
	if m := extensionsModuleOf(app); m != nil {
		m.SetPorts(extensionsPorts(app, web.guards()))
		routes = append(routes, m.Routes)
	}
	return web.routeSetup(routeModules{V1: func(v1 *echo.Group) {
		for _, add := range routes {
			add(v1)
		}
	}})
}

// MobileApp is the mobile server's app. The mobile server (mobile/) builds and runs it through
// the functions below, so it doesn't import internal/core (refactor step S-19); it goes away
// with core.App.
type MobileApp = core.App

// NewMobileApp builds the mobile server's app on dataDir, listening on port, with
// MobileConfigOptions.
func NewMobileApp(dataDir string, port int) *MobileApp {
	flags := core.SeanimeFlags{
		DataDir:          dataDir,
		Port:             port,
		IsDesktopSidecar: false,
	}
	return core.NewApp(MobileConfigOptions(flags), nil)
}

// NewMobileEchoApp builds the mobile server's Echo app, serving the web interface from webFS.
func NewMobileEchoApp(app *MobileApp, webFS *embed.FS) *echo.Echo {
	return core.NewEchoApp(app, webFS)
}

// InitMobileRoutes mounts the modules' routes of mobileModuleRoutes with the route setup of the
// normal server (initRoutes).
func InitMobileRoutes(app *MobileApp, e *echo.Echo) {
	initRoutes(app, e, mobileModuleRoutes(app))
}

// RunMobileEchoServer starts the mobile server's HTTP server (it returns once it listens).
func RunMobileEchoServer(app *MobileApp, e *echo.Echo) {
	core.RunEchoServer(app, e)
}
