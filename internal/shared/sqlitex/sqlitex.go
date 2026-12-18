package sqlitex

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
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
	gdb, err := gorm.Open(sqlite.Open(path+"?"+DSNPragmas(opts)), &gorm.Config{
		Logger:                 gormlogger.Discard,
		SkipDefaultTransaction: true,
	})
	if err != nil {
		return nil, fmt.Errorf("sqlitex: open %s: %w", path, err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		return nil, err
	}
	if path == Memory {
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
