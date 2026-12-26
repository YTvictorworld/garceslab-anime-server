package host

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"seanime/internal/host/seanimedb"
	catalogsqlite "seanime/internal/modules/catalog/infrastructure/sqlite"
	playbacksqlite "seanime/internal/modules/playback/infrastructure/sqlite"
	releasessqlite "seanime/internal/modules/releases/infrastructure/sqlite"
	"sort"
	"strings"
	"testing"

	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/modules/debrid"
	"seanime/internal/shared/sqlitex"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Refactor step S-20: seanime.db is migrated by versioned migrations per owner (version 1 of
// each is GORM's AutoMigrate of the owner's models) instead of one AutoMigrate call on every
// start. These tests check that a new file gets the same schema as before, and that a file from
// the old code keeps its schema and its rows and only gains schema_versions.

// migrateTheOldWay migrates a file as the server did before S-20: the modules' and the parked
// features' models first (ExtraModels), then internal/database's list, in its order.
func migrateTheOldWay(t *testing.T, gdb *gorm.DB) {
	t.Helper()
	var extra []any
	extra = append(extra, debrid.Models()...)
	for _, p := range parkedDatabaseModels() {
		extra = append(extra, p.Models...)
	}
	require.NoError(t, gdb.AutoMigrate(extra...))
	require.NoError(t, gdb.AutoMigrate(
		&models.LocalFiles{}, &models.Settings{}, &models.Account{}, &models.Mal{}, &releasessqlite.AutoSelectProfile{},
		&models.SilencedMediaEntry{}, &models.Theme{}, &models.PlaylistEntry{}, &models.Playlist{},
		&models.TorrentstreamSettings{}, &playbacksqlite.TorrentstreamHistory{}, &models.MediastreamSettings{},
		&catalogsqlite.MediaFiller{}, &models.DebridSettings{}, &models.DummyDebridSettings{}, &models.DebridTorrentItem{},
		&models.PluginData{}, &models.CustomSourceCollection{}, &catalogsqlite.CustomSourceIdentifier{}, &models.MediaMetadataParent{},
	))
}

func openSeanimeFile(t *testing.T, path string) *gorm.DB {
	t.Helper()
	f, err := sqlitex.Open(path, sqlitex.Options{BusyTimeout: 30000 * 1e6})
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })
	return f.Gorm()
}

// sqliteSchema is the file's schema (type, name, table and SQL of every object) sorted by name,
// without schema_versions and SQLite's own tables.
func sqliteSchema(t *testing.T, gdb *gorm.DB) string {
	t.Helper()
	var rows []struct{ Type, Name, TblName, SQL string }
	require.NoError(t, gdb.Raw(`SELECT type, name, tbl_name AS tbl_name, COALESCE(sql, '') AS sql FROM sqlite_master
WHERE name NOT LIKE 'sqlite_%' AND name <> 'schema_versions'`).Scan(&rows).Error)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Type+" "+r.Name+" ON "+r.TblName+"\n"+r.SQL)
	}
	sort.Strings(out)
	return strings.Join(out, "\n\n")
}

func tableRowCounts(t *testing.T, gdb *gorm.DB) map[string]int {
	t.Helper()
	var tables []string
	require.NoError(t, gdb.Raw(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'schema_versions'`).Scan(&tables).Error)
	out := map[string]int{}
	for _, name := range tables {
		var n int
		require.NoError(t, gdb.Raw(`SELECT COUNT(*) FROM "`+name+`"`).Scan(&n).Error)
		out[name] = n
	}
	return out
}

func seanimeMigrationCount() int {
	n := 0
	for _, s := range seanimedb.Schemas(databaseModels()...) {
		n += len(s.Migrations)
	}
	return n
}

func seanimeOwners() []string {
	var out []string
	for _, s := range seanimedb.Schemas(databaseModels()...) {
		out = append(out, s.Module)
	}
	return out
}

// A new seanime.db gets the same tables, columns and indexes as before S-20, and every owner is
// recorded at version 1.
func TestSeanimeDBSchemasOnANewFileMatchTheOldAutoMigrate(t *testing.T) {
	dir := t.TempDir()
	old := openSeanimeFile(t, filepath.Join(dir, "old.db"))
	migrateTheOldWay(t, old)

	logger := zerolog.Nop()
	database, err := seanimedb.Open(dir, "seanime", &logger, seanimedb.Options{Extra: databaseModels()})
	require.NoError(t, err)
	t.Cleanup(func() { closeDatabase(database) })

	assert.Equal(t, sqliteSchema(t, old), withoutTablesAddedSince(sqliteSchema(t, database.Handle().Gorm())))
	for _, s := range seanimedb.Schemas(databaseModels()...) {
		v, err := sqlitex.ModuleVersion(database.Handle().Gorm(), s.Module)
		require.NoError(t, err)
		assert.Equal(t, len(s.Migrations), v, s.Module)
	}
	assert.ElementsMatch(t, []string{
		"debrid", "parked/onlinestream", "parked/manga", "parked/torrentclients", "parked/autodownloader", "parked/scanner",
		"library", "settings", "catalog", "releases", "parked/torrentstream", "playback", "extensions",
	}, seanimeOwners(), "one schema per owner of internal/archtest/table_owners.txt with tables in seanime.db")
}

// addedTables are the tables the versioned migrations added after S-20 (playback version 3, #100:
// the OCR tracks): a file from the old code gets them, the old AutoMigrate never made them.
var addedTables = []string{"ocr_tracks"}

// addedTableSchema is the added tables' part of a schema dump.
func addedTableSchema(schema string) string {
	var kept []string
	full := strings.Split(schema, "\n\n")
	rest := map[string]bool{}
	for _, e := range strings.Split(withoutTablesAddedSince(schema), "\n\n") {
		rest[e] = true
	}
	for _, e := range full {
		if !rest[e] {
			kept = append(kept, e)
		}
	}
	return strings.Join(kept, "\n\n")
}

// withoutTablesAddedSince removes the added tables (and their indexes) from a schema dump.
func withoutTablesAddedSince(schema string) string {
	var kept []string
	for _, entry := range strings.Split(schema, "\n\n") {
		added := false
		for _, table := range addedTables {
			if strings.HasPrefix(entry, "table "+table+" ON ") || strings.Contains(strings.SplitN(entry, "\n", 2)[0], " ON "+table) {
				added = true
			}
		}
		if !added {
			kept = append(kept, entry)
		}
	}
	return strings.Join(kept, "\n\n")
}

// A seanime.db from the old code, with data, keeps its schema and its rows; only schema_versions
// is added. A second start changes nothing.
// expectedSchemaChanges removes from a schema dump the changes the migrations are meant to make
// on a file from an older build (as scripts/migrations-check.sh does): #337 dropped the DEFAULT
// true of settings.rich_presence_use_media_title_status, and GORM's rebuild of the table leaves
// SQLite's text after the rename (CREATE TABLE "settings"  ().
func expectedSchemaChanges(schema string) string {
	schema = withoutTablesAddedSince(schema)
	schema = strings.ReplaceAll(schema, "CREATE TABLE \"settings\"  (", "CREATE TABLE `settings` (")
	schema = strings.ReplaceAll(schema, "`rich_presence_use_media_title_status` numeric DEFAULT true", "`rich_presence_use_media_title_status` numeric")
	// playback version 2 (#100) adds the video conversion settings' columns to
	// mediastream_settings (SQLite writes the columns it adds as ", `name` type").
	conversion := ",`max_simultaneous_conversions` integer,`conversion_cpu_pause` integer,`conversion_gpu_pause` integer,`conversion_cpu_resume` integer,`conversion_gpu_resume` integer"
	schema = strings.ReplaceAll(schema, strings.ReplaceAll(conversion, ",`", ", `"), conversion)
	if !strings.Contains(schema, conversion) {
		schema = strings.ReplaceAll(schema, "`transcode_hw_accel_custom_settings` text)", "`transcode_hw_accel_custom_settings` text"+conversion+")")
	}
	return schema
}

// A seanime.db from the old code, with data, keeps its tables and its rows; only schema_versions
// is added (and the expected #337 change). The old file is built from a fixed snapshot of the
// schema release v1.1.0 created (testdata/seanime_db_v1.1.0_schema.sql), not from the current
// models. Its schema then equals a new file's; a second start changes nothing.
func TestSeanimeDBSchemasOnAFileFromTheOldCode(t *testing.T) {
	snapshot, err := os.ReadFile(filepath.Join("testdata", "seanime_db_v1.1.0_schema.sql"))
	require.NoError(t, err)
	dir := t.TempDir()
	old := openSeanimeFile(t, filepath.Join(dir, "seanime.db"))
	for _, stmt := range strings.Split(string(snapshot), ";\n") {
		if strings.TrimSpace(stmt) != "" {
			require.NoError(t, old.Exec(stmt).Error, stmt)
		}
	}
	for _, stmt := range []string{
		"INSERT INTO settings (id, library_path, rich_presence_use_media_title_status, enable_rich_presence) VALUES (1, '/anime', 0, 1)",
		"INSERT INTO themes (id) VALUES (1)",
		"INSERT INTO local_files (value) VALUES (CAST('[]' AS BLOB))",
		"INSERT INTO silenced_media_entries (id) VALUES (21)",
		"INSERT INTO auto_select_profiles (value) VALUES (CAST('{}' AS BLOB))",
		"INSERT INTO plugin_data (plugin_id, data) VALUES ('p', CAST('{}' AS BLOB))",
		"INSERT INTO debrid_settings (id, provider) VALUES (1, 'torbox')",
		"INSERT INTO playlists (name) VALUES ('list')",
		"INSERT INTO mediastream_settings (id, transcode_enabled, ffmpeg_path) VALUES (1, 1, '/usr/bin/ffmpeg')",
	} {
		require.NoError(t, old.Exec(stmt).Error, stmt)
	}
	schemaBefore, rowsBefore := sqliteSchema(t, old), tableRowCounts(t, old)
	require.Contains(t, schemaBefore, "DEFAULT true", "the v1.1.0 snapshot still has the #337 DEFAULT")

	logger := zerolog.Nop()
	freshDB, err := seanimedb.Open(t.TempDir(), "seanime", &logger, seanimedb.Options{Extra: databaseModels()})
	require.NoError(t, err)
	freshSchema := sqliteSchema(t, freshDB.Handle().Gorm())
	closeDatabase(freshDB)

	for range 2 {
		database, err := seanimedb.Open(dir, "seanime", &logger, seanimedb.Options{Extra: databaseModels()})
		require.NoError(t, err)
		got := sqliteSchema(t, database.Handle().Gorm())
		assert.Equal(t, expectedSchemaChanges(schemaBefore), expectedSchemaChanges(got), "only the expected change")
		assert.Equal(t, withoutTablesAddedSince(freshSchema), expectedSchemaChanges(got), "the same schema as a new file")
		// The added tables (#100: ocr_tracks, playback version 3) exist, as on a new file, empty.
		assert.Equal(t, addedTableSchema(freshSchema), addedTableSchema(got))
		assert.Contains(t, got, "CREATE TABLE `ocr_tracks`")
		wantRows := maps.Clone(rowsBefore)
		for _, table := range addedTables {
			wantRows[table] = 0
		}
		assert.Equal(t, wantRows, tableRowCounts(t, database.Handle().Gorm()))
		// #100: the existing transcoding settings keep their values; the new conversion settings
		// are NULL, so the defaults apply.
		var ms struct {
			FfmpegPath string
			Limit      *int
		}
		require.NoError(t, database.Handle().Gorm().Raw("SELECT ffmpeg_path, max_simultaneous_conversions AS \"limit\" FROM mediastream_settings WHERE id = 1").Scan(&ms).Error)
		require.Equal(t, "/usr/bin/ffmpeg", ms.FfmpegPath)
		require.Nil(t, ms.Limit)
		var flag bool
		require.NoError(t, database.Handle().Gorm().Raw("SELECT rich_presence_use_media_title_status FROM settings WHERE id = 1").Scan(&flag).Error)
		assert.False(t, flag, "a stored false stays false")
		var versions int
		require.NoError(t, database.Handle().Gorm().Raw("SELECT COUNT(*) FROM schema_versions").Scan(&versions).Error)
		assert.Equal(t, seanimeMigrationCount(), versions, "one row per migration of every owner")
		var ok string
		require.NoError(t, database.Handle().Gorm().Raw("PRAGMA integrity_check").Scan(&ok).Error)
		assert.Equal(t, "ok", ok)
		closeDatabase(database)
	}
}

// A file whose debrid version 1 was recorded by a caller without the debrid module's own model
// (mobile, tests: Models nil) still gets debrid_transfer_hashes when the full server opens it: the
// additive AutoMigrate of every start creates it.
func TestDebridTableAfterAStartWithoutTheModuleModels(t *testing.T) {
	logger := zerolog.Nop()
	dir := t.TempDir()
	first, err := seanimedb.Open(dir, "seanime", &logger, seanimedb.Options{})
	require.NoError(t, err)
	v, err := sqlitex.ModuleVersion(first.Handle().Gorm(), "debrid")
	require.NoError(t, err)
	require.Equal(t, 1, v)
	has, err := sqlitex.TableExists(first.Handle().Gorm(), "debrid_transfer_hashes")
	require.NoError(t, err)
	require.False(t, has)
	closeDatabase(first)

	full, err := seanimedb.Open(dir, "seanime", &logger, seanimedb.Options{Extra: databaseModels()})
	require.NoError(t, err)
	t.Cleanup(func() { closeDatabase(full) })
	has, err = sqlitex.TableExists(full.Handle().Gorm(), "debrid_transfer_hashes")
	require.NoError(t, err)
	assert.True(t, has)
}

func closeDatabase(database *db.Database) {
	if sqlDB, err := database.Handle().Gorm().DB(); err == nil {
		_ = sqlDB.Close()
	}
}

// settingsColumns is the settings table's columns as SQLite reports them (name, type, NOT NULL,
// DEFAULT, primary key), whatever the text of its CREATE TABLE.
func settingsColumns(t *testing.T, gdb *gorm.DB) []string {
	t.Helper()
	var cols []struct {
		Name      string
		Type      string
		NotNull   int
		DfltValue *string
		Pk        int
	}
	require.NoError(t, gdb.Raw("SELECT name, type, \"notnull\" AS not_null, dflt_value, pk FROM pragma_table_info('settings')").Scan(&cols).Error)
	out := make([]string, 0, len(cols))
	for _, c := range cols {
		d := "<none>"
		if c.DfltValue != nil {
			d = *c.DfltValue
		}
		out = append(out, fmt.Sprintf("%s %s notnull=%d default=%s pk=%d", c.Name, c.Type, c.NotNull, d, c.Pk))
	}
	return out
}

// #337 removed the DEFAULT true of settings.rich_presence_use_media_title_status. A file whose
// settings version 1 ran before that (the first version of S-20) still has it; settings version
// 2 rebuilds the table without it, keeping the rows and their values (a stored false stays false),
// and ends with the same columns as a new file. A second start changes nothing.
func TestSettingsV2DropsTheOldDefaultOnAFileFromTheFirstS20Code(t *testing.T) {
	logger := zerolog.Nop()
	open := func(dir string) *db.Database {
		database, err := seanimedb.Open(dir, "seanime", &logger, seanimedb.Options{Extra: databaseModels()})
		require.NoError(t, err)
		return database
	}

	freshDir := t.TempDir()
	fresh := open(freshDir)
	t.Cleanup(func() { closeDatabase(fresh) })
	want := settingsColumns(t, fresh.Handle().Gorm())

	// A file as the first S-20 code left it: settings version 1 with the old model (DEFAULT
	// true on the column), no version 2, a saved row with the option turned off.
	dir := t.TempDir()
	database := open(dir)
	g := database.Handle().Gorm()
	var createSQL string
	require.NoError(t, g.Raw("SELECT sql FROM sqlite_master WHERE name = 'settings'").Scan(&createSQL).Error)
	const col = "`rich_presence_use_media_title_status` numeric"
	require.Contains(t, createSQL, col)
	oldSQL := strings.Replace(strings.Replace(createSQL, col, col+" DEFAULT true", 1), "CREATE TABLE `settings`", "CREATE TABLE `settings_old_model`", 1)
	for _, stmt := range []string{
		oldSQL,
		"DROP TABLE settings",
		"ALTER TABLE settings_old_model RENAME TO settings",
		"INSERT INTO settings (id, library_path, rich_presence_use_media_title_status, enable_rich_presence) VALUES (1, '/anime', 0, 1)",
		"DELETE FROM schema_versions WHERE module = 'settings' AND version = 2",
	} {
		require.NoError(t, g.Exec(stmt).Error, stmt)
	}
	require.NotEqual(t, want, settingsColumns(t, g), "the old file has the DEFAULT")
	rowsBefore := tableRowCounts(t, g)
	closeDatabase(database)

	for range 2 {
		database := open(dir)
		g := database.Handle().Gorm()
		assert.Equal(t, want, settingsColumns(t, g), "the same columns as a new file")
		assert.Equal(t, rowsBefore, tableRowCounts(t, g))
		var row struct {
			LibraryPath                     string
			RichPresenceUseMediaTitleStatus bool
			EnableRichPresence              bool
		}
		require.NoError(t, g.Raw("SELECT library_path, rich_presence_use_media_title_status, enable_rich_presence FROM settings WHERE id = 1").Scan(&row).Error)
		assert.Equal(t, "/anime", row.LibraryPath)
		assert.False(t, row.RichPresenceUseMediaTitleStatus, "a stored false stays false")
		assert.True(t, row.EnableRichPresence)
		v, err := sqlitex.ModuleVersion(g, "settings")
		require.NoError(t, err)
		assert.Equal(t, 2, v)
		var ok string
		require.NoError(t, g.Raw("PRAGMA integrity_check").Scan(&ok).Error)
		assert.Equal(t, "ok", ok)
		closeDatabase(database)
	}
}
