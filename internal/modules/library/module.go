// Package library is the per-profile library: the watch history and "continue watching"
// (continuity), the progress of an episode written to the profile's list, and the lists
// themselves (see README.md: refactor step S-17c moves them here in phases).
//
// This file wires the module (only internal/host imports it): New builds the use cases of
// application/ and the adapters of infrastructure/ from what host passes in Deps. Other code uses
// the module only through contracts/.
package library

import (
	"seanime/internal/database/db"
	appcontinuity "seanime/internal/modules/library/application/continuity"
	continuity "seanime/internal/modules/library/contracts/continuity"
	"seanime/internal/modules/library/infrastructure/sqlite"
	"seanime/internal/profiles"
	"seanime/internal/util/filecache"

	"github.com/rs/zerolog"
)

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

// NewProfileHistory builds the per-profile watch history store on profiles.db (watch_history and
// episode_progress). core.NewApp calls it (internal/host passes this function) when it builds the
// profiles runtime, which plugs it into continuity.
func NewProfileHistory(svc *profiles.Service) continuity.HistoryStore {
	return sqlite.NewHistoryStore(svc.DB())
}

// NewContinuity builds the watch history manager ("continue watching" and the resume position).
// Legacy code builds it through core.NewApp (internal/host passes this function), because the
// players that record the history are built there.
func NewContinuity(fileCacher *filecache.Cacher, logger *zerolog.Logger, database *db.Database) continuity.Manager {
	return appcontinuity.NewManager(&appcontinuity.NewManagerOptions{
		FileCacher: fileCacher,
		Logger:     logger,
		Database:   database,
	})
}
