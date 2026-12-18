package host

import (
	"seanime/internal/core"
	"seanime/internal/handlers"
)

// The mobile server (mobile/) builds core.App and its routes itself, without run.go or the other
// modules. Before the playback module (refactor step S-15) core always built the players and the
// debrid client, and the legacy handlers always served the per-device manual tracking routes, so
// mobile gets the playback module the same way the normal server does: these two functions are
// its wiring for mobile.

// MobileConfigOptions are core's options for the mobile server: its flags and the playback
// module's constructor (newPlayback, as in run.go).
func MobileConfigOptions(flags core.SeanimeFlags) *core.ConfigOptions {
	return &core.ConfigOptions{
		Flags:       flags,
		NewPlayback: newPlayback,
	}
}

// MobileModuleRoutes are the modules' routes the mobile server mounts: the playback module's
// (the per-device manual tracking), with the same ports as in the normal server (playbackPorts).
func MobileModuleRoutes(app *core.App) handlers.ModuleRoutes {
	m := playbackModuleOf(app)
	if m == nil {
		return handlers.ModuleRoutes{}
	}
	m.SetPorts(playbackPorts(app))
	return handlers.ModuleRoutes{V1: m.Routes}
}
