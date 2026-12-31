package store_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	catalogsqlite "seanime/internal/modules/catalog/infrastructure/sqlite"
	librarysqlite "seanime/internal/modules/library/infrastructure/sqlite"
	settings "seanime/internal/modules/profiles/contracts/settings"
	profilessqlite "seanime/internal/modules/profiles/infrastructure/sqlite"
	"seanime/internal/modules/profiles/infrastructure/store"
	"seanime/internal/shared/sqlitex"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Refactor step S-20 splits profiles.db's single migration list into one versioned list per
// module (profiles, library, catalog; internal/host runs them in that order). These tests check
// that the split changes nothing in the file: a new file gets the same schema as the old list
// made, a file made by the old list is only given the schema_versions table, and an older build
// still opens a file made by the new code.

func moduleSchemas() []sqlitex.ModuleSchema {
	return []sqlitex.ModuleSchema{profilessqlite.Schema(store.OthersForTest(), nil), librarysqlite.Schema(), catalogsqlite.Schema()}
}

func openFile(t *testing.T, path string) *gorm.DB {
	t.Helper()
	db, err := sqlitex.Open(path, store.ConnOptions())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db.Gorm()
}

// schemaOf returns the file's schema (type, name, table and SQL of every object), sorted by name,
// without schema_versions and SQLite's own tables.
func schemaOf(t *testing.T, db *gorm.DB) []string {
	t.Helper()
	var rows []struct{ Type, Name, TblName, SQL string }
	require.NoError(t, db.Raw(`SELECT type, name, tbl_name AS tbl_name, COALESCE(sql, '') AS sql FROM sqlite_master
WHERE name NOT LIKE 'sqlite_%' AND name <> 'schema_versions' ORDER BY name`).Scan(&rows).Error)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Type+" "+r.Name+" ON "+r.TblName+"\n"+r.SQL)
	}
	sort.Strings(out)
	return out
}

func legacyVersion(t *testing.T, db *gorm.DB) int {
	t.Helper()
	var v int
	require.NoError(t, db.Raw("SELECT COALESCE(MAX(version), 0) FROM profiles_schema_version").Scan(&v).Error)
	return v
}

func moduleVersions(t *testing.T, db *gorm.DB) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, m := range []string{"profiles", "library", "catalog"} {
		v, err := sqlitex.ModuleVersion(db, m)
		require.NoError(t, err)
		out[m] = v
	}
	return out
}

func migrateModules(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, sqlitex.Migrate(context.Background(), db, moduleSchemas()...))
}

// fixture fills a file with one row in every table (a profile with list entries, a custom list,
// favourites, history, progress, activity, settings, theme, auto-select, audit, a snapshot).
func fixture(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, stmt := range []string{
		`INSERT INTO profiles_meta (key, value) VALUES ('secret', 'x')`,
		`INSERT INTO profiles (id, name, avatar_id, created_at, updated_at) VALUES (1, 'Ana', 'a1', 1, 1)`,
		`INSERT INTO profile_devices (client_id, profile_id, last_seen_at) VALUES ('c1', 1, 1)`,
		`INSERT INTO list_entries (id, profile_id, media_type, media_id, status, created_at, updated_at) VALUES (1, 1, 'ANIME', 21, 'CURRENT', 1, 1)`,
		`INSERT INTO favourites (profile_id, kind, ref_id, created_at) VALUES (1, 'ANIME', 21, 1)`,
		`INSERT INTO custom_lists (id, profile_id, media_type, name, created_at) VALUES (1, 1, 'ANIME', 'Fav', 1)`,
		`INSERT INTO custom_list_items (list_id, entry_id, added_at) VALUES (1, 1, 1)`,
		`INSERT INTO watch_history (profile_id, media_id, episode_number, kind, position_sec, duration, time_added, time_updated) VALUES (1, 21, 3, 'debrid', 10, 1400, 1, 1)`,
		`INSERT INTO episode_progress (profile_id, media_id, episode_number, position_sec, duration, updated_at) VALUES (1, 21, 3, 10, 1400, 1)`,
		`INSERT INTO activity_log (profile_id, media_type, media_id, kind, created_at) VALUES (1, 'ANIME', 21, 'added', 1)`,
		`INSERT INTO profile_settings (profile_id, value, updated_at) VALUES (1, '{}', 1)`,
		`INSERT INTO profile_theme (profile_id, value, updated_at) VALUES (1, '{}', 1)`,
		`INSERT INTO profile_autoselect (profile_id, value, updated_at) VALUES (1, '{}', 1)`,
		`INSERT INTO profile_audit (actor_profile_id, target_profile_id, target_name, action, created_at) VALUES (1, 1, 'Ana', 'create', 1)`,
		`INSERT INTO media_snapshots (media_id, media_type, payload, fetched_at) VALUES (21, 'ANIME', '{}', 1)`,
	} {
		require.NoError(t, db.Exec(stmt).Error, stmt)
	}
}

func rowCounts(t *testing.T, db *gorm.DB) map[string]int {
	t.Helper()
	var tables []string
	require.NoError(t, db.Raw(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT IN ('schema_versions', 'profiles_schema_version')`).Scan(&tables).Error)
	out := map[string]int{}
	for _, name := range tables {
		var n int
		require.NoError(t, db.Raw(`SELECT COUNT(*) FROM "`+name+`"`).Scan(&n).Error)
		out[name] = n
	}
	return out
}

func checkIntegrity(t *testing.T, db *gorm.DB) {
	t.Helper()
	var ok string
	require.NoError(t, db.Raw("PRAGMA integrity_check").Scan(&ok).Error)
	assert.Equal(t, "ok", ok)
	var fk []map[string]any
	require.NoError(t, db.Raw("PRAGMA foreign_key_check").Scan(&fk).Error)
	assert.Empty(t, fk)
}

// A new file gets exactly the schema the old list made, and the old version table at its last
// version (so an older build opens it).
func TestModuleSchemasOnANewFileMatchTheOldList(t *testing.T) {
	dir := t.TempDir()
	old := openFile(t, filepath.Join(dir, "old.db"))
	require.NoError(t, store.MigrateToForTest(old, store.LatestVersion()))
	fresh := openFile(t, filepath.Join(dir, "new.db"))
	migrateModules(t, fresh)

	assert.Equal(t, strings.Join(schemaOf(t, old), "\n\n"), strings.Join(schemaOf(t, fresh), "\n\n"))
	assert.Equal(t, store.LatestVersion(), legacyVersion(t, fresh))
	assert.Equal(t, map[string]int{"profiles": 3, "library": 1, "catalog": 1}, moduleVersions(t, fresh))
	fixture(t, fresh)
	checkIntegrity(t, fresh)
}

// A file made by the old list (with data) is only given schema_versions: same schema, same rows,
// the old version table untouched; a second run changes nothing.
func TestModuleSchemasAdoptAFileFromTheOldList(t *testing.T) {
	db := openFile(t, filepath.Join(t.TempDir(), "profiles.db"))
	require.NoError(t, store.MigrateToForTest(db, store.LatestVersion()))
	fixture(t, db)
	schemaBefore, rowsBefore := schemaOf(t, db), rowCounts(t, db)

	migrateModules(t, db)
	assert.Equal(t, schemaBefore, schemaOf(t, db))
	assert.Equal(t, rowsBefore, rowCounts(t, db))
	assert.Equal(t, store.LatestVersion(), legacyVersion(t, db))
	assert.Equal(t, map[string]int{"profiles": 3, "library": 1, "catalog": 1}, moduleVersions(t, db))
	checkIntegrity(t, db)

	migrateModules(t, db)
	assert.Equal(t, schemaBefore, schemaOf(t, db))
	assert.Equal(t, rowsBefore, rowCounts(t, db))
	var n int
	require.NoError(t, db.Raw("SELECT COUNT(*) FROM schema_versions").Scan(&n).Error)
	assert.Equal(t, 5, n, "one row per module version (profiles 1 to 3, library, catalog), not one more")
}

// A file from before phase 4 (old version 1) gets the old version 2 step first, exactly as an old
// build did, keeping its audit rows.
func TestModuleSchemasUpgradeAFileAtTheOldFirstVersion(t *testing.T) {
	dir := t.TempDir()
	db := openFile(t, filepath.Join(dir, "v1.db"))
	require.NoError(t, store.MigrateToForTest(db, 1))
	require.NoError(t, db.Exec(`INSERT INTO profiles (id, name, avatar_id, created_at, updated_at) VALUES (1, 'Ana', 'a1', 1, 1)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO profile_audit (actor_profile_id, target_profile_id, target_name, action, created_at) VALUES (1, 1, 'Ana', 'create', 1)`).Error)

	migrateModules(t, db)
	want := openFile(t, filepath.Join(dir, "v2.db"))
	require.NoError(t, store.MigrateToForTest(want, store.LatestVersion()))
	assert.Equal(t, schemaOf(t, want), schemaOf(t, db))
	assert.Equal(t, store.LatestVersion(), legacyVersion(t, db))
	var audits int
	require.NoError(t, db.Raw("SELECT COUNT(*) FROM profile_audit").Scan(&audits).Error)
	assert.Equal(t, 1, audits)
	checkIntegrity(t, db)
}

// An older build (the old list, as store.Open runs it) opens a file the new code made, and finds
// nothing to do.
func TestAnOlderBuildOpensANewFile(t *testing.T) {
	dir := t.TempDir()
	db := openFile(t, filepath.Join(dir, store.FileName))
	migrateModules(t, db)
	fixture(t, db)
	before := schemaOf(t, db)

	st, err := store.Open(dir, store.OtherTables{Library: librarysqlite.LegacyProfilesDBTables(), Catalog: catalogsqlite.LegacyProfilesDBTables()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })
	v, err := st.SchemaVersion()
	require.NoError(t, err)
	assert.Equal(t, store.LatestVersion(), v)
	assert.Equal(t, before, schemaOf(t, st.DB()))
}

// Version 2 drops the per-profile translation choices that became server settings; only
// autoTranslateSubtitles stays, and rows without them are not touched.
func TestRetiredTranslationPrefsAreDropped(t *testing.T) {
	db := openFile(t, filepath.Join(t.TempDir(), "p.db"))
	migrateModules(t, db)
	now := 1
	require.NoError(t, db.Exec(`INSERT INTO profiles(name, avatar_id, created_at, updated_at) VALUES ('Ana','a',1,1), ('Bruno','b',1,1)`).Error)
	old := `{"player":{"tv":{"autoTranslateSubtitles":false,"translationTarget":"es-ES","translationPreset":"calidad","translationGapFallback":"none","autoSyncSubtitles":true,"prepareNextEpisode":false,"subtitleFontSize":40}}}`
	untouched := `{"player": {"tv": {"subtitleFontSize": 30}}}`
	require.NoError(t, db.Exec(`INSERT INTO profile_settings(profile_id, value, updated_at) VALUES (1, ?, ?), (2, ?, ?)`, old, now, untouched, now).Error)
	require.NoError(t, db.Exec(`DELETE FROM schema_versions WHERE module = 'profiles' AND version >= 2`).Error)
	migrateModules(t, db)
	var a, b string
	require.NoError(t, db.Raw(`SELECT value FROM profile_settings WHERE profile_id = 1`).Scan(&a).Error)
	require.NoError(t, db.Raw(`SELECT value FROM profile_settings WHERE profile_id = 2`).Scan(&b).Error)
	for _, k := range []string{"translationTarget", "translationPreset", "translationGapFallback", "autoSyncSubtitles", "prepareNextEpisode"} {
		assert.NotContains(t, a, k)
	}
	assert.Contains(t, a, `"autoTranslateSubtitles":false`)
	assert.Contains(t, a, `"subtitleFontSize":40`)
	assert.Equal(t, untouched, b, "a row without them stays byte for byte the same")
}

// Version 3 (#101) copies the server's viewer settings into every profile once: a profile keeps
// the values it already had, gets the server's for the rest, and its row becomes version 2. It
// never runs again, so a later change of the server's values doesn't reach existing profiles.
func TestViewerSettingsAreCopiedIntoEveryProfileOnce(t *testing.T) {
	db := openFile(t, filepath.Join(t.TempDir(), "p.db"))
	require.NoError(t, sqlitex.Migrate(context.Background(), db, profilessqlite.Schema(store.OthersForTest(), nil), librarysqlite.Schema(), catalogsqlite.Schema()))
	require.NoError(t, db.Exec(`INSERT INTO profiles(name, avatar_id, created_at, updated_at, deleted_at) VALUES ('Ana','a',1,1,NULL), ('Bruno','b',1,1,NULL), ('Carla','c',1,1,5)`).Error)
	// Ana chose her own trailers and score display; Bruno has no settings row; Carla is in the trash.
	require.NoError(t, db.Exec(`INSERT INTO profile_settings(profile_id, version, value, updated_at) VALUES
(1, 1, '{"library":{"disableAnimeCardTrailers":false},"anilist":{"hideAudienceScore":true},"player":{"tv":{"subtitleFontSize":40}}}', 1)`).Error)
	require.NoError(t, db.Exec(`DELETE FROM schema_versions WHERE module = 'profiles' AND version = 3`).Error)

	calls := 0
	server := func() *settings.ProfileSettings {
		calls++
		return &settings.ProfileSettings{
			Library:       &settings.ProfileLibraryOverrides{DisableAnimeCardTrailers: new(true), ShowTorrentAvailability: new(true), AutoUpdateProgress: new(true)},
			Anilist:       &settings.ProfileAnilistOverrides{HideAudienceScore: new(false)},
			Torrentstream: &settings.ProfileTorrentstreamOverrides{AutoSelect: new(true), PreferredResolution: new("720"), IncludeInLibrary: new(false)},
			Debrid:        &settings.ProfileDebridOverrides{StreamAutoSelect: new(true), StreamPreferredResolution: new("1080"), IncludeDebridStreamInLibrary: new(true)},
		}
	}
	migrate := func() {
		require.NoError(t, sqlitex.Migrate(context.Background(), db, profilessqlite.Schema(store.OthersForTest(), server), librarysqlite.Schema(), catalogsqlite.Schema()))
	}
	migrate()
	read := func(id int) (settings.ProfileSettings, int) {
		var row struct {
			Value   string
			Version int
		}
		require.NoError(t, db.Raw(`SELECT value, version FROM profile_settings WHERE profile_id = ?`, id).Scan(&row).Error)
		var s settings.ProfileSettings
		require.NoError(t, json.Unmarshal([]byte(row.Value), &s))
		return s, row.Version
	}

	ana, v := read(1)
	assert.Equal(t, settings.CurrentVersion, v)
	assert.False(t, *ana.Library.DisableAnimeCardTrailers, "her own value stays")
	assert.True(t, *ana.Anilist.HideAudienceScore, "her own value stays")
	assert.True(t, *ana.Library.ShowTorrentAvailability, "the server's value for the rest")
	assert.Equal(t, "720", *ana.Torrentstream.PreferredResolution)
	assert.Equal(t, "1080", *ana.Debrid.StreamPreferredResolution)
	assert.JSONEq(t, `{"tv":{"subtitleFontSize":40}}`, string(ana.Player), "the player preferences are kept")

	for _, id := range []int{2, 3} {
		p, v := read(id)
		assert.Equal(t, settings.CurrentVersion, v)
		assert.True(t, *p.Library.DisableAnimeCardTrailers)
		assert.False(t, *p.Anilist.HideAudienceScore)
		assert.True(t, *p.Torrentstream.AutoSelect)
		assert.True(t, *p.Debrid.IncludeDebridStreamInLibrary)
	}

	// Once: the server's values change later, the migration doesn't run again.
	migrate()
	assert.Equal(t, 1, calls)
	bruno, _ := read(2)
	assert.Equal(t, "720", *bruno.Torrentstream.PreferredResolution)
	checkIntegrity(t, db)
}

// On a new file (no profiles yet) version 3 has nothing to copy.
func TestViewerSettingsCopyOnANewFile(t *testing.T) {
	db := openFile(t, filepath.Join(t.TempDir(), "p.db"))
	require.NoError(t, sqlitex.Migrate(context.Background(), db, profilessqlite.Schema(store.OthersForTest(), func() *settings.ProfileSettings {
		return &settings.ProfileSettings{Debrid: &settings.ProfileDebridOverrides{StreamAutoSelect: new(true)}}
	}), librarysqlite.Schema(), catalogsqlite.Schema()))
	var n int
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM profile_settings`).Scan(&n).Error)
	assert.Zero(t, n)
	assert.Equal(t, 3, moduleVersions(t, db)["profiles"])
}
