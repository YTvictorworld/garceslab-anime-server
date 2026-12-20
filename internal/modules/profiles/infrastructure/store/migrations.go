package store

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// migration is one versioned schema step. Migrations are append-only: never edit
// a released one, add a new version instead.
type migration struct {
	version    int
	name       string
	statements []string
}

// OtherTables are the statements of the old list's version 1 that create the other modules'
// tables in profiles.db, in the old order: the library's (list_entries … activity_log) and the
// catalog's (media_snapshots). Their owners' infrastructure holds them (the same text as their own
// version 1); internal/host passes them (refactor step S-19 (c)).
type OtherTables struct {
	Library []string
	Catalog []string
}

// migrations is the old list (a function: modules have no package-level variables).
func migrations(others OtherTables) []migration {
	return []migration{
		{version: 1, name: "initial schema", statements: schemaV1(others)},
		{version: 2, name: "phase 4: profile_audit details and more actions", statements: schemaV2Phase4Audit()},
	}
}

// LatestVersion is the schema version this build expects.
func LatestVersion() int { list := migrations(OtherTables{}); return list[len(list)-1].version }

func migrate(ctx context.Context, db *gorm.DB, others OtherTables) error {
	return applyMigrations(ctx, db, migrations(others))
}

// applyMigrations applies the steps of list newer than the database's version.
func applyMigrations(ctx context.Context, db *gorm.DB, list []migration) error {
	latest := list[len(list)-1].version
	if err := db.WithContext(ctx).Exec(`CREATE TABLE IF NOT EXISTS profiles_schema_version (
  version    INTEGER PRIMARY KEY,
  name       TEXT    NOT NULL,
  applied_at INTEGER NOT NULL
)`).Error; err != nil {
		return fmt.Errorf("profiles store: create schema version table: %w", err)
	}

	current, err := currentVersion(db)
	if err != nil {
		return err
	}
	if current > latest {
		return fmt.Errorf("profiles store: database schema version %d is newer than this build (%d)", current, latest)
	}

	for _, m := range list {
		if m.version <= current {
			continue
		}
		err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			for _, stmt := range m.statements {
				if err := tx.Exec(stmt).Error; err != nil {
					return fmt.Errorf("%w\n%s", err, stmt)
				}
			}
			return tx.Exec("INSERT INTO profiles_schema_version (version, name, applied_at) VALUES (?, ?, ?)",
				m.version, m.name, time.Now().Unix()).Error
		})
		if err != nil {
			return fmt.Errorf("profiles store: migration %d (%s): %w", m.version, m.name, err)
		}
	}
	return nil
}

func currentVersion(db *gorm.DB) (int, error) {
	var v int
	if err := db.Raw("SELECT COALESCE(MAX(version), 0) FROM profiles_schema_version").Scan(&v).Error; err != nil {
		return 0, fmt.Errorf("profiles store: read schema version: %w", err)
	}
	return v, nil
}

// schemaV1 is the full schema from the plan (§3.1), with the confirmed changes:
// no default/remembered profile, nullable argon2id PIN, soft delete, plus
// profile_audit (§3.3) and profiles_meta for server-side secrets.
func schemaV1(others OtherTables) []string {
	var out []string
	out = append(out,
		`CREATE TABLE profiles_meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
)`,

		`CREATE TABLE profiles (
  id               INTEGER PRIMARY KEY AUTOINCREMENT,
  name             TEXT    NOT NULL COLLATE NOCASE UNIQUE,
  avatar_id        TEXT    NOT NULL,
  color            TEXT,
  pin_hash         TEXT,
  pin_failed       INTEGER NOT NULL DEFAULT 0,
  pin_locked_until INTEGER,
  token_version    INTEGER NOT NULL DEFAULT 1,
  sort_order       INTEGER NOT NULL DEFAULT 0,
  score_format     TEXT    NOT NULL DEFAULT 'POINT_10_DECIMAL'
                   CHECK (score_format IN ('POINT_100','POINT_10_DECIMAL','POINT_10','POINT_5','POINT_3')),
  title_language   TEXT    NOT NULL DEFAULT 'ROMAJI',
  deleted_at       INTEGER,
  created_at       INTEGER NOT NULL,
  updated_at       INTEGER NOT NULL,
  last_used_at     INTEGER
)`,

		// Current device <-> profile session (event routing and lanes). Never used to
		// remember a profile across app launches.
		`CREATE TABLE profile_devices (
  client_id    TEXT    NOT NULL PRIMARY KEY,
  profile_id   INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  platform     TEXT,
  last_seen_at INTEGER NOT NULL
)`,
		`CREATE INDEX ix_profile_devices_profile ON profile_devices(profile_id)`,

		// The library's tables (its infrastructure owns their statements, the same text).
	)
	out = append(out, others.Library...)
	out = append(out,

		`CREATE TABLE profile_settings (
  profile_id INTEGER PRIMARY KEY REFERENCES profiles(id) ON DELETE CASCADE,
  version    INTEGER NOT NULL DEFAULT 1,
  value      TEXT    NOT NULL,
  updated_at INTEGER NOT NULL
)`,
		`CREATE TABLE profile_theme (
  profile_id INTEGER PRIMARY KEY REFERENCES profiles(id) ON DELETE CASCADE,
  value      TEXT    NOT NULL,
  updated_at INTEGER NOT NULL
)`,
		`CREATE TABLE profile_autoselect (
  profile_id INTEGER PRIMARY KEY REFERENCES profiles(id) ON DELETE CASCADE,
  value      TEXT    NOT NULL,
  updated_at INTEGER NOT NULL
)`,

		// Global metadata, no profile_id: the catalog's table (its infrastructure owns the statements, the same text).
	)
	out = append(out, others.Catalog...)
	return append(out,

		// Who did what to which profile (§3.3). The target has no FK so the row
		// survives the purge of the profile; the actor is kept as NULL if purged.
		`CREATE TABLE profile_audit (
  id                INTEGER PRIMARY KEY AUTOINCREMENT,
  actor_profile_id  INTEGER REFERENCES profiles(id) ON DELETE SET NULL,
  target_profile_id INTEGER NOT NULL,
  target_name       TEXT    NOT NULL,
  action            TEXT    NOT NULL CHECK (action IN ('create','update','delete','restore','purge','pin_set','pin_change','pin_remove')),
  created_at        INTEGER NOT NULL
)`,
		`CREATE INDEX ix_profile_audit_time ON profile_audit(created_at DESC)`,
	)
}

// schemaV2Phase4Audit (phase 4) rebuilds profile_audit, because SQLite can't
// change a CHECK constraint in place:
//   - `detail`: a short human-readable note (old -> new name, changed fields,
//     import source), NULL when there is nothing to add;
//   - the action list moves from a CHECK to Go (profiles.Audit*), so new actions
//     (rename, import, export...) don't need another table rebuild;
//   - an index to list one profile's history.
//
// Existing rows are kept with their ids.
func schemaV2Phase4Audit() []string {
	return []string{
		`CREATE TABLE profile_audit_p4 (
  id                INTEGER PRIMARY KEY AUTOINCREMENT,
  actor_profile_id  INTEGER REFERENCES profiles(id) ON DELETE SET NULL,
  target_profile_id INTEGER NOT NULL,
  target_name       TEXT    NOT NULL,
  action            TEXT    NOT NULL CHECK (length(action) BETWEEN 1 AND 32),
  detail            TEXT    CHECK (detail IS NULL OR length(detail) <= 300),
  created_at        INTEGER NOT NULL
)`,
		`INSERT INTO profile_audit_p4 (id, actor_profile_id, target_profile_id, target_name, action, detail, created_at)
SELECT id, actor_profile_id, target_profile_id, target_name, action, NULL, created_at FROM profile_audit`,
		`DROP TABLE profile_audit`,
		`ALTER TABLE profile_audit_p4 RENAME TO profile_audit`,
		`CREATE INDEX ix_profile_audit_time ON profile_audit(created_at DESC)`,
		`CREATE INDEX ix_profile_audit_target ON profile_audit(target_profile_id, created_at DESC)`,
	}
}

// LegacyVersionsTable is the table where profiles.db recorded its schema version before
// versioned migrations per module (refactor step S-20). It stays, frozen at LatestVersion, so an
// older build still opens the file.
const LegacyVersionsTable = "profiles_schema_version"

// MigrateLegacy brings a file made before S-20 (it has LegacyVersionsTable) to LatestVersion
// with the old list, exactly as before; at LatestVersion it changes nothing. The profiles
// module's version 1 runs it on such files.
func MigrateLegacy(tx *gorm.DB, others OtherTables) error {
	return applyMigrations(context.Background(), tx, migrations(others))
}

// RecordLegacyVersions creates LegacyVersionsTable and records every version of the old list, on
// a new file whose tables the modules' version 1 created: an older build then sees a file at its
// own version and opens it as it is.
func RecordLegacyVersions(tx *gorm.DB) error {
	if err := tx.Exec(`CREATE TABLE IF NOT EXISTS profiles_schema_version (
  version    INTEGER PRIMARY KEY,
  name       TEXT    NOT NULL,
  applied_at INTEGER NOT NULL
)`).Error; err != nil {
		return fmt.Errorf("profiles store: create schema version table: %w", err)
	}
	for _, m := range migrations(OtherTables{}) {
		if err := tx.Exec("INSERT INTO profiles_schema_version (version, name, applied_at) VALUES (?, ?, ?)",
			m.version, m.name, time.Now().Unix()).Error; err != nil {
			return fmt.Errorf("profiles store: record schema version %d: %w", m.version, err)
		}
	}
	return nil
}
