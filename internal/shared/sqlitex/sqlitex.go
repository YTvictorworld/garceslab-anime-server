package sqlitex

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// Memory is the path of a private in-memory database (tests).
const Memory = ":memory:"

// ErrForeignKeysDisabled is returned by Open when Options.ForeignKeys is set and the connection
// does not enforce foreign keys.
var ErrForeignKeysDisabled = errors.New("sqlitex: PRAGMA foreign_keys is not enabled")

// Options are the connection options of a file. Zero values leave SQLite's defaults, except the
// journal mode, which is always WAL.
type Options struct {
	// ForeignKeys turns on foreign key enforcement (foreign_keys(1)); Open then checks it is on.
	ForeignKeys bool
	// BusyTimeout is how long a connection waits for a lock (busy_timeout, in milliseconds).
	BusyTimeout time.Duration
	// Synchronous is the synchronous pragma ("NORMAL", "FULL"...); empty: SQLite's default.
	Synchronous string
	// MaxOpenConns, MaxIdleConns and ConnMaxLifetime size the pool of a file (ignored for
	// Memory, which always has one connection).
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration

	// The options below keep seanime.db opening exactly as internal/database/db opened it before
	// refactor step S-19 (c); profiles.db leaves them unset.

	// Pragmas, when set, is the `_pragma=` part of the connection string as it is, instead of
	// DSNPragmas(opts) (seanime.db sets busy_timeout before journal_mode).
	Pragmas string
	// Logger, when set, logs GORM's errors to it (error level, slow queries over a second, no
	// "record not found"); nil discards GORM's logs.
	Logger *zerolog.Logger
	// DefaultTransactions keeps GORM's default transaction around each write (GORM's
	// SkipDefaultTransaction is false); false skips it.
	DefaultTransactions bool
	// PoolForMemory applies MaxOpenConns, MaxIdleConns and ConnMaxLifetime to Memory too, instead
	// of one connection.
	PoolForMemory bool
}

// DB is an open database file.
type DB struct {
	gorm *gorm.DB
	path string
}

// DSNPragmas returns the `_pragma=` part of the connection string for opts, in a fixed order:
// foreign_keys, journal_mode, busy_timeout, synchronous.
func DSNPragmas(opts Options) string {
	parts := make([]string, 0, 4)
	if opts.ForeignKeys {
		parts = append(parts, "_pragma=foreign_keys(1)")
	}
	parts = append(parts, "_pragma=journal_mode(WAL)")
	if opts.BusyTimeout > 0 {
		parts = append(parts, "_pragma=busy_timeout("+strconv.FormatInt(opts.BusyTimeout.Milliseconds(), 10)+")")
	}
	if s := strings.TrimSpace(opts.Synchronous); s != "" {
		parts = append(parts, "_pragma=synchronous("+s+")")
	}
	return strings.Join(parts, "&")
}

// Open opens (or creates) the database at path (Memory for an in-memory one) with opts. The
// folder must exist.
func Open(path string, opts Options) (*DB, error) {
	pragmas := opts.Pragmas
	if pragmas == "" {
		pragmas = DSNPragmas(opts)
	}
	var logger gormlogger.Interface = gormlogger.Discard
	if opts.Logger != nil {
		logger = gormlogger.New(
			opts.Logger,
			gormlogger.Config{
				SlowThreshold:             time.Second,
				LogLevel:                  gormlogger.Error,
				IgnoreRecordNotFoundError: true,
				ParameterizedQueries:      false,
				Colorful:                  true,
			},
		)
	}
	gdb, err := gorm.Open(sqlite.Open(path+"?"+pragmas), &gorm.Config{
		Logger:                 logger,
		SkipDefaultTransaction: !opts.DefaultTransactions,
	})
	if err != nil {
		return nil, fmt.Errorf("sqlitex: open %s: %w", path, err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		return nil, err
	}
	if path == Memory && !opts.PoolForMemory {
		// Every connection to ":memory:" is a separate database.
		sqlDB.SetMaxOpenConns(1)
	} else {
		if opts.MaxOpenConns > 0 {
			sqlDB.SetMaxOpenConns(opts.MaxOpenConns)
		}
		if opts.MaxIdleConns > 0 {
			sqlDB.SetMaxIdleConns(opts.MaxIdleConns)
		}
		if opts.ConnMaxLifetime > 0 {
			sqlDB.SetConnMaxLifetime(opts.ConnMaxLifetime)
		}
	}
	if opts.ForeignKeys {
		if err := checkForeignKeys(gdb); err != nil {
			_ = sqlDB.Close()
			return nil, err
		}
	}
	return &DB{gorm: gdb, path: path}, nil
}

// checkForeignKeys fails unless the connection enforces foreign keys.
func checkForeignKeys(gdb *gorm.DB) error {
	var fk int
	if err := gdb.Raw("PRAGMA foreign_keys").Scan(&fk).Error; err != nil {
		return fmt.Errorf("sqlitex: read foreign_keys pragma: %w", err)
	}
	if fk != 1 {
		return ErrForeignKeysDisabled
	}
	return nil
}

// IsRecordNotFound reports whether err says a looked-up row doesn't exist, for code that doesn't
// import GORM.
func IsRecordNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}

// Gorm returns the GORM handle. Only the owner's infrastructure uses it.
func (d *DB) Gorm() *gorm.DB { return d.gorm }

// Path returns the path the database was opened with.
func (d *DB) Path() string { return d.path }

// Close closes the database.
func (d *DB) Close() error {
	sqlDB, err := d.gorm.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}
