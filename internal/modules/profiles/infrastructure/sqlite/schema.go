package sqlite

import (
	"encoding/json"
	"fmt"
	settings "seanime/internal/modules/profiles/contracts/settings"
	"seanime/internal/modules/profiles/infrastructure/store"
	"seanime/internal/shared/sqlitex"
	"time"

	"gorm.io/gorm"
)

// Schema is the profiles module's versioned migrations in profiles.db (refactor step S-20). Its
// version 1 is the snapshot of its tables as every build since phase 4 left them (the old list
// of internal/profiles/store, versions 1 and 2):
//   - on a file made before S-20 (it has the old version table), it brings the file to the old
//     list's last version exactly as before (nothing to do on a file at version 2) and changes
//     nothing else;
//   - on a new file, it creates the module's tables and records the old list's versions in the
//     old table, so an older build opens the file as one of its own.
//
// It runs before the library's and the catalog's (their tables reference profiles(id)).
// others are the old list's statements of the library's and the catalog's tables. viewerDefaults
// returns the server's values of the per-profile settings (read from seanime.db), which version 3
// copies into every profile; nil (tests, a build without them) copies nothing.
func Schema(others store.OtherTables, viewerDefaults func() *settings.ProfileSettings) sqlitex.ModuleSchema {
	return sqlitex.ModuleSchema{
		Module: "profiles",
		Migrations: []sqlitex.Migration{
			{Version: 1, Name: "snapshot of the profiles tables", Apply: func(tx *gorm.DB) error { return applySchemaV1(tx, others) }},
			{Version: 2, Name: "drop the retired per-profile translation preferences", Apply: dropRetiredTranslationPrefs},
			{Version: 3, Name: "copy the server's viewer settings into every profile", Apply: func(tx *gorm.DB) error {
				return copyViewerDefaults(tx, viewerDefaults)
			}},
		},
	}
}

func applySchemaV1(tx *gorm.DB, others store.OtherTables) error {
	legacy, err := sqlitex.TableExists(tx, store.LegacyVersionsTable)
	if err != nil {
		return err
	}
	if legacy {
		return store.MigrateLegacy(tx, others)
	}
	if err := sqlitex.ExecAll(schemaV1()...)(tx); err != nil {
		return err
	}
	return store.RecordLegacyVersions(tx)
}

// schemaV1 creates the profiles module's tables as the old list left them: profile_audit in its
// phase 4 form, written as SQLite stores it after the old rebuild renamed it.
func schemaV1() []string {
	return []string{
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
		`CREATE TABLE profile_devices (
  client_id    TEXT    NOT NULL PRIMARY KEY,
  profile_id   INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  platform     TEXT,
  last_seen_at INTEGER NOT NULL
)`,
		`CREATE INDEX ix_profile_devices_profile ON profile_devices(profile_id)`,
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
		`CREATE TABLE "profile_audit" (
  id                INTEGER PRIMARY KEY AUTOINCREMENT,
  actor_profile_id  INTEGER REFERENCES profiles(id) ON DELETE SET NULL,
  target_profile_id INTEGER NOT NULL,
  target_name       TEXT    NOT NULL,
  action            TEXT    NOT NULL CHECK (length(action) BETWEEN 1 AND 32),
  detail            TEXT    CHECK (detail IS NULL OR length(detail) <= 300),
  created_at        INTEGER NOT NULL
)`,
		`CREATE INDEX ix_profile_audit_time ON profile_audit(created_at DESC)`,
		`CREATE INDEX ix_profile_audit_target ON profile_audit(target_profile_id, created_at DESC)`,
	}
}

// dropRetiredTranslationPrefs removes, from the stored TV player preferences, the subtitle
// translation choices that became server settings (variant, quality, gap display, timing
// correction, "prepare the next episode"); only autoTranslateSubtitles stays per profile. Only
// rows that have one of them are rewritten, so every other row stays byte for byte the same.
func dropRetiredTranslationPrefs(tx *gorm.DB) error {
	keys := []string{"translationTarget", "translationPreset", "translationGapFallback", "autoSyncSubtitles", "prepareNextEpisode"}
	for _, k := range keys {
		path := "$.player.tv." + k
		if err := tx.Exec(`UPDATE profile_settings SET value = json_remove(value, ?)
WHERE json_valid(value) AND json_type(value, ?) IS NOT NULL`, path, path).Error; err != nil {
			return err
		}
	}
	return nil
}

// copyViewerDefaults gives every profile (in the trash too) the server's values of the settings
// that became per profile (#101: trailers, availability, the streaming preferences, and the older
// per-profile fields it didn't have its own value for), once. A value the profile already has
// stays. The rows become profile_settings version 2. A row that can't be read is left as it is
// (the store refuses it as before, rather than lose it).
func copyViewerDefaults(tx *gorm.DB, viewerDefaults func() *settings.ProfileSettings) error {
	if viewerDefaults == nil {
		return nil
	}
	defaults := viewerDefaults()
	if defaults == nil {
		return nil
	}
	var ids []int64
	if err := tx.Raw("SELECT id FROM profiles ORDER BY id").Scan(&ids).Error; err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, id := range ids {
		var values []string
		if err := tx.Raw("SELECT value FROM profile_settings WHERE profile_id = ?", id).Scan(&values).Error; err != nil {
			return err
		}
		cur := &settings.ProfileSettings{}
		if len(values) > 0 {
			if err := json.Unmarshal([]byte(values[0]), cur); err != nil {
				continue
			}
		}
		data, err := json.Marshal(cur.WithDefaults(defaults))
		if err != nil {
			return fmt.Errorf("profile %d: %w", id, err)
		}
		if err := tx.Exec(`INSERT INTO profile_settings (profile_id, version, value, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT(profile_id) DO UPDATE SET version = excluded.version, value = excluded.value, updated_at = excluded.updated_at`,
			id, settings.CurrentVersion, string(data), now).Error; err != nil {
			return err
		}
	}
	return nil
}
