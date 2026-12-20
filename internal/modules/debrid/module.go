// Package debrid is the debrid services module: the Provider contract and the adapters of
// TorBox, Real-Debrid, AllDebrid, Premiumize and the dummy provider, with the module's own table
// (refactor step S-13; see README.md).
//
// This file wires the module (only internal/host imports it): New builds the provider factory
// from what host passes in Deps. Other code uses the module only through contracts/.
package debrid

import (
	"seanime/internal/database/db"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/modules/debrid/infrastructure/alldebrid"
	"seanime/internal/modules/debrid/infrastructure/dummy"
	"seanime/internal/modules/debrid/infrastructure/premiumize"
	"seanime/internal/modules/debrid/infrastructure/realdebrid"
	"seanime/internal/modules/debrid/infrastructure/sqlite"
	"seanime/internal/modules/debrid/infrastructure/torbox"
	"seanime/internal/modules/debrid/webapi"

	"github.com/rs/zerolog"
)

// Deps is what the module needs from internal/host. Today host gets them from core.NewApp, which
// builds the debrid client (legacy) and asks for the provider factory with them.
type Deps struct {
	Logger *zerolog.Logger
	// Database is the app database (seanime.db). Premiumize keeps its transfer hashes in the
	// module's table debrid_transfer_hashes, and the dummy provider reads its settings
	// (dummy_debrid_settings, still read and saved through internal/database).
	Database *db.Database
	// DummyEnabled is the dummy provider's feature flag.
	DummyEnabled bool
}

// Module is the debrid module. It has no routes of its own and no background work yet: the debrid
// routes are its Web (NewWeb, refactor step S-19 (b)), which host mounts; the debrid client is the
// playback module's.
type Module struct {
	deps           Deps
	transferHashes *sqlite.TransferHashes
}

var _ debrid.ProviderFactory = (*Module)(nil)

// New builds the module from its Deps.
func New(deps Deps) *Module {
	return &Module{
		deps:           deps,
		transferHashes: sqlite.NewTransferHashes(deps.Database.Handle().Gorm()),
	}
}

// Providers is the provider factory the debrid client uses.
func (m *Module) Providers() debrid.ProviderFactory { return m }

// NewProvider builds the provider adapter called name (debrid.ProviderFactory). It is the switch
// that was in the debrid client's InitializeProvider, unchanged.
func (m *Module) NewProvider(name string) (debrid.Provider, bool) {
	switch name {
	case "torbox":
		return torbox.NewTorBox(m.deps.Logger), true
	case "realdebrid":
		return realdebrid.NewRealDebrid(m.deps.Logger), true
	case "alldebrid":
		return alldebrid.NewAllDebrid(m.deps.Logger), true
	case "premiumize":
		return premiumize.NewPremiumize(m.deps.Logger, sqlite.NewHashStore(m.transferHashes, "premiumize")), true
	case "dummy":
		if m.deps.DummyEnabled {
			return dummy.New(m.deps.Logger, m.deps.Database), true
		}
		m.deps.Logger.Warn().Msg("debrid: Dummy provider is disabled")
		return nil, false
	default:
		return nil, false
	}
}

// Web is the debrid routes that moved from internal/handlers (refactor step S-19 (b)): the debrid
// settings and the torrents on the debrid account. internal/host builds them with NewWeb and
// mounts them on the normal server and on the mobile server, which has no debrid module.
type (
	Web         = webapi.Handler
	WebDeps     = webapi.Deps
	WebApp      = webapi.App
	WebSecurity = webapi.Security
)

// NewWeb builds the debrid routes from the legacy app (an adapter over core.App) and the security
// module's checks.
func NewWeb(deps WebDeps) *Web { return webapi.NewHandler(deps) }

// Models are the GORM models of the module's own tables in seanime.db. internal/host passes them
// to the app database, which migrates them with its own models.
func Models() []any {
	return sqlite.Models()
}
