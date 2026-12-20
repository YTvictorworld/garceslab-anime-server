// Package seanimedb opens seanime.db, runs its migrations and builds the app database that the
// legacy code uses (internal/database/db.Database) from the parts of the modules that own its
// tables (refactor step S-19 (c)). Only internal/host and tests use it: it imports the owners'
// module roots, which give it their tables and their table code.
//
// Tests of packages that need an app database (through internal/testutil) register OpenForTests
// from an external test file (testutil.UseDatabaseOpener), because their own test files can't
// import this package without an import cycle.
package seanimedb

import (
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/database/db"
	"seanime/internal/modules/catalog"
	"seanime/internal/modules/debrid"
	"seanime/internal/modules/library"
	"seanime/internal/modules/playback"
	"seanime/internal/modules/releases"
	"seanime/internal/modules/settings"
	"seanime/internal/shared/sqlitex"
	"time"

	"github.com/rs/zerolog"
)

// pragmas are run on every new connection by the glebarez/modernc driver, which only reads
// `_pragma=` (plus `_time_format`, `_txlock`). Seanime wrote mattn-style options here
// (`_busy_timeout=30000&_journal_mode=WAL&_synchronous=NORMAL&_cache_size=1000&_foreign_keys=on`)
// and the driver ignored all of them, so seanime.db really ran in rollback-journal mode
// (DELETE) with synchronous=FULL and a 5 s busy timeout: every save created, fsynced and
// deleted a `-journal` file (issue #162). Foreign keys stay off and the cache size stays the
// default, as they always were in practice.
const pragmas = "_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"

// Options are the optional parts of Open.
type Options struct {
	// Database are the settings stores the app database uses (nil ones: new, empty stores).
	Database db.Options
	// Extra are the GORM models of seanime.db's tables that the normal server adds, by owner: the
	// debrid module's own table and the parked features' (internal/host passes them). Their
	// owners' versioned migrations include them (Schemas), and they are in the additive
	// AutoMigrate of every start (refactor step S-20). nil: only ownerTables (tests, mobile).
	Extra []sqlitex.OwnedModels
}

// ConnOptions are seanime.db's connection options. They must not change: an existing file has to
// open exactly as before (internal/database/db opened it this way until refactor step S-19 (c)).
func ConnOptions(logger *zerolog.Logger) sqlitex.Options {
	return sqlitex.Options{
		Pragmas:             pragmas,
		Logger:              logger,
		DefaultTransactions: true,
		PoolForMemory:       true,
		MaxOpenConns:        3,
		MaxIdleConns:        2,
		ConnMaxLifetime:     time.Hour,
	}
}

// Path returns the path of <dbName>.db in appDataDir, or sqlitex.Memory with an empty appDataDir
// or TEST_ENV=true (tests).
func Path(appDataDir, dbName string) string {
	if os.Getenv("TEST_ENV") == "true" || appDataDir == "" {
		return sqlitex.Memory
	}
	return filepath.Join(appDataDir, dbName+".db")
}

// Open opens <appDataDir>/<dbName>.db, runs its migrations and builds the app database on it.
func Open(appDataDir, dbName string, logger *zerolog.Logger, opts Options) (*db.Database, error) {
	handle, err := sqlitex.Open(Path(appDataDir, dbName), ConnOptions(logger))
	if err != nil {
		return nil, err
	}

	// Migrate tables
	if err := migrateTables(handle.Gorm(), opts.Extra); err != nil {
		// The caller decides: the server stops (core.NewApp), cmd/migrate-databases reports it.
		logger.Error().Err(err).Msg("db: Failed to migrate the database")
		_ = handle.Close()
		return nil, err
	}

	logger.Info().Str("name", fmt.Sprintf("%s.db", dbName)).Msg("db: Database instantiated")

	return db.New(handle, logger, opts.Database, parts(handle, logger, opts.Database)), nil
}

// parts builds the modules' parts of the app database on handle.
func parts(handle *sqlitex.DB, logger *zerolog.Logger, stores db.Options) db.Parts {
	return db.Parts{
		AppSettings: settings.NewSeanimeDBStore(handle, logger, stores.SettingsStore),
		Catalog:     catalog.NewSeanimeDBStore(handle, logger),
		Library:     library.NewSeanimeDBStore(handle, logger),
		Releases:    releases.NewSeanimeDBStore(handle),
		Debrid:      debrid.NewSeanimeDBStore(handle, logger, stores.DebridSettingsStore, stores.DummyDebridSettingsStore),
		Playback:    playback.NewSeanimeDBStore(handle, logger, stores.MediastreamSettingsStore),
	}
}

// OpenForTests opens the app database with ownerTables and extra and new settings stores, as
// tests opened it with db.NewDatabase and db.NewDatabaseWithOptions before refactor step
// S-19 (c). Test packages register it with testutil.UseDatabaseOpener.
func OpenForTests(appDataDir, dbName string, logger *zerolog.Logger, extra ...sqlitex.OwnedModels) (*db.Database, error) {
	return Open(appDataDir, dbName, logger, Options{Extra: extra})
}
