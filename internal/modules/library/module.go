// Package library is the per-profile library: the watch history and "continue watching"
// (continuity), the progress of an episode written to the profile's list, and the lists
// themselves (see README.md: refactor step S-17c moves them here in phases).
//
// This file wires the module (only internal/host imports it): New builds the use cases of
// application/ and the adapters of infrastructure/ from what host passes in Deps. Other code uses
// the module only through contracts/.
package library

// Deps is what the module needs from internal/host.
type Deps struct{}

// Module is the library module. It has no routes and no background work yet: the library
// endpoints are still legacy code (internal/handlers).
type Module struct {
	deps Deps
}

// New builds the module from its Deps.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}
