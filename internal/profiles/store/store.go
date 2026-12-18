// Package store is the schema of profiles.db, the SQLite database that holds local profiles and
// all per-profile user data: its connection options and its hand-written migrations, one list
// for the whole file, whose tables belong to several modules (profiles, library, catalog;
// internal/archtest/table_owners.txt). internal/host opens the file through
// internal/shared/sqlitex and runs Migrate (refactor step S-12); Open does both, for tests. The
// migrations move per module in refactor step S-20.
package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/shared/sqlitex"
	"time"

	"gorm.io/gorm"
)

// FileName is the database file name inside the app data directory.
const FileName = "profiles.db"

// ErrForeignKeysDisabled is returned when the connection does not enforce foreign keys.
var ErrForeignKeysDisabled = sqlitex.ErrForeignKeysDisabled

// ConnOptions are the connection options of profiles.db. They must not change: an existing file
// has to open exactly as before. internal/shared/sqlitex turns them into the glebarez/modernc
// driver's `_pragma=` options (the `_foreign_keys=on` syntax used elsewhere in Seanime is
// mattn-only and ignored by this driver):
//
//	_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(30000)&_pragma=synchronous(NORMAL)
func ConnOptions() sqlitex.Options {
	return sqlitex.Options{
		ForeignKeys:     true,
		BusyTimeout:     30 * time.Second,
		Synchronous:     "NORMAL",
		MaxOpenConns:    4,
		MaxIdleConns:    2,
		ConnMaxLifetime: time.Hour,
	}
}

// Path returns the path of profiles.db in dataDir (creating the folder), or sqlitex.Memory for an
// empty dataDir (tests).
func Path(dataDir string) (string, error) {
	if dataDir == "" {
		return sqlitex.Memory, nil
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", fmt.Errorf("profiles store: create data dir: %w", err)
	}
	return filepath.Join(dataDir, FileName), nil
}

// Migrate applies the pending migrations of profiles.db. The schema is one versioned list for the
// whole file, whose tables belong to several modules (internal/archtest/table_owners.txt); it
// stays here until the migrations are split per module (refactor step S-20).
func Migrate(db *sqlitex.DB) error {
	return migrate(context.Background(), db.Gorm())
}

// Store is an open profiles.db with its schema applied.
type Store struct {
	handle *sqlitex.DB
	db     *gorm.DB
	path   string
}

// Open opens (or creates) <dataDir>/profiles.db, checks that foreign keys are
// enforced and runs pending migrations. An empty dataDir opens an in-memory
// database (single connection), which is meant for tests.
func Open(dataDir string) (*Store, error) {
	path, err := Path(dataDir)
	if err != nil {
		return nil, err
	}
	return OpenPath(path)
}

// OpenPath opens the database at an explicit path (":memory:" allowed).
func OpenPath(path string) (*Store, error) {
	handle, err := sqlitex.Open(path, ConnOptions())
	if err != nil {
		return nil, fmt.Errorf("profiles store: %w", err)
	}
	if err := Migrate(handle); err != nil {
		_ = handle.Close()
		return nil, err
	}
	return &Store{handle: handle, db: handle.Gorm(), path: path}, nil
}

// Handle returns the open file, as internal/host passes it to the modules.
func (s *Store) Handle() *sqlitex.DB { return s.handle }

// DB returns the GORM handle. Schema changes must go through migrations.
func (s *Store) DB() *gorm.DB { return s.db }

// Path returns the database path.
func (s *Store) Path() string { return s.path }

// SchemaVersion returns the applied schema version.
func (s *Store) SchemaVersion() (int, error) {
	return currentVersion(s.db)
}

func (s *Store) Close() error { return s.handle.Close() }

// ProfileScopedTables are the tables with a direct `profile_id` foreign key
// (ON DELETE CASCADE). custom_list_items is scoped through custom_lists and
// list_entries. Every query on these tables must filter by profile_id.
var ProfileScopedTables = []string{
	"profile_devices",
	"list_entries",
	"favourites",
	"custom_lists",
	"watch_history",
	"episode_progress",
	"activity_log",
	"profile_settings",
	"profile_theme",
	"profile_autoselect",
}
