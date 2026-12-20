package sqlitex

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// VersionsTable records the schema version of every module in a database file: one row per
// applied migration (module, version). Each file has its own (refactor step S-20).
const VersionsTable = "schema_versions"

// Migration is one versioned schema step of a module. Migrations are append-only: a released
// step never changes, a new version is added instead.
type Migration struct {
	Version int
	Name    string
	// Apply runs the step. It runs inside a transaction, with the row that records it.
	Apply func(tx *gorm.DB) error
}

// ModuleSchema is the list of migrations of one module in one database file.
type ModuleSchema struct {
	// Module is the owner of the tables (as in internal/archtest/table_owners.txt).
	Module     string
	Migrations []Migration
	// AdoptTables are the tables version 1 creates. In a file made before versioned migrations
	// (no row for the module yet) where all of them already exist, version 1 is recorded without
	// running: it is the snapshot of the schema those files already have. Some but not all of
	// them existing is an error. Empty: version 1 always runs once, so it must work on a file
	// that already has the tables (GORM's AutoMigrate does).
	AdoptTables []string
}

// Migrate applies the pending migrations of each schema, in the order given (a module whose
// tables reference another's comes after it). A module recorded at a newer version than the
// build knows is an error (the file comes from a newer build).
func Migrate(ctx context.Context, db *gorm.DB, schemas ...ModuleSchema) error {
	if err := validateSchemas(schemas); err != nil {
		return err
	}
	if err := db.WithContext(ctx).Exec(`CREATE TABLE IF NOT EXISTS ` + VersionsTable + ` (
  module     TEXT    NOT NULL,
  version    INTEGER NOT NULL,
  name       TEXT    NOT NULL,
  applied_at INTEGER NOT NULL,
  PRIMARY KEY (module, version)
)`).Error; err != nil {
		return fmt.Errorf("sqlitex: create %s: %w", VersionsTable, err)
	}
	for _, s := range schemas {
		if err := migrateModule(ctx, db, s); err != nil {
			return err
		}
	}
	return nil
}

func validateSchemas(schemas []ModuleSchema) error {
	seen := map[string]bool{}
	for _, s := range schemas {
		if strings.TrimSpace(s.Module) == "" {
			return errors.New("sqlitex: a schema without a module name")
		}
		if seen[s.Module] {
			return fmt.Errorf("sqlitex: module %q has two schemas in one file", s.Module)
		}
		seen[s.Module] = true
		if len(s.Migrations) == 0 {
			return fmt.Errorf("sqlitex: module %q has no migrations", s.Module)
		}
		for i, m := range s.Migrations {
			if m.Version != i+1 {
				return fmt.Errorf("sqlitex: module %q: migration %d has version %d, want %d (versions start at 1, without gaps)", s.Module, i, m.Version, i+1)
			}
			if m.Apply == nil {
				return fmt.Errorf("sqlitex: module %q: migration %d has no Apply", s.Module, m.Version)
			}
		}
	}
	return nil
}

// ModuleVersion returns the version recorded for module (0: none).
func ModuleVersion(db *gorm.DB, module string) (int, error) {
	var v int
	if err := db.Raw("SELECT COALESCE(MAX(version), 0) FROM "+VersionsTable+" WHERE module = ?", module).Scan(&v).Error; err != nil {
		return 0, fmt.Errorf("sqlitex: read the version of %s: %w", module, err)
	}
	return v, nil
}

// TableExists reports whether the file has a table with that name.
func TableExists(db *gorm.DB, name string) (bool, error) {
	var n int
	if err := db.Raw("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?", name).Scan(&n).Error; err != nil {
		return false, fmt.Errorf("sqlitex: look for table %s: %w", name, err)
	}
	return n > 0, nil
}

func migrateModule(ctx context.Context, db *gorm.DB, s ModuleSchema) error {
	latest := s.Migrations[len(s.Migrations)-1].Version
	current, err := ModuleVersion(db, s.Module)
	if err != nil {
		return err
	}
	if current > latest {
		return fmt.Errorf("sqlitex: module %s: the database is at schema version %d, newer than this build (%d)", s.Module, current, latest)
	}

	if current == 0 && len(s.AdoptTables) > 0 {
		adopt, err := shouldAdopt(db, s)
		if err != nil {
			return err
		}
		if adopt {
			if err := record(db.WithContext(ctx), s.Module, s.Migrations[0]); err != nil {
				return fmt.Errorf("sqlitex: module %s: record the existing schema as version 1: %w", s.Module, err)
			}
			current = 1
		}
	}

	for _, m := range s.Migrations {
		if m.Version <= current {
			continue
		}
		err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := m.Apply(tx); err != nil {
				return err
			}
			return record(tx, s.Module, m)
		})
		if err != nil {
			return fmt.Errorf("sqlitex: module %s: migration %d (%s): %w", s.Module, m.Version, m.Name, err)
		}
	}
	return nil
}

// shouldAdopt reports whether all of the module's version 1 tables exist (none: false; some: an
// error, the file is in a state no build made).
func shouldAdopt(db *gorm.DB, s ModuleSchema) (bool, error) {
	var missing []string
	for _, t := range s.AdoptTables {
		ok, err := TableExists(db, t)
		if err != nil {
			return false, err
		}
		if !ok {
			missing = append(missing, t)
		}
	}
	switch len(missing) {
	case 0:
		return true, nil
	case len(s.AdoptTables):
		return false, nil
	default:
		return false, fmt.Errorf("sqlitex: module %s: some of its tables exist and some don't (missing: %s)", s.Module, strings.Join(missing, ", "))
	}
}

func record(tx *gorm.DB, module string, m Migration) error {
	return tx.Exec("INSERT INTO "+VersionsTable+" (module, version, name, applied_at) VALUES (?, ?, ?, ?)",
		module, m.Version, m.Name, time.Now().Unix()).Error
}

// ExecAll returns an Apply that runs the statements in order.
func ExecAll(statements ...string) func(tx *gorm.DB) error {
	return func(tx *gorm.DB) error {
		for _, stmt := range statements {
			if err := tx.Exec(stmt).Error; err != nil {
				return fmt.Errorf("%w\n%s", err, stmt)
			}
		}
		return nil
	}
}

// AutoMigrate returns an Apply that runs GORM's AutoMigrate on the models: it creates the
// missing tables, columns and indexes and leaves existing data alone, exactly as the server did
// on every start before versioned migrations. It is the version 1 of the modules whose tables
// are GORM models.
func AutoMigrate(models ...any) func(tx *gorm.DB) error {
	return func(tx *gorm.DB) error {
		if len(models) == 0 {
			return nil
		}
		return tx.AutoMigrate(models...)
	}
}
