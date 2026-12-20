package host

import (
	"fmt"
	"path/filepath"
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
		&models.LocalFiles{}, &models.Settings{}, &models.Account{}, &models.Mal{}, &models.AutoSelectProfile{},
		&models.SilencedMediaEntry{}, &models.Theme{}, &models.PlaylistEntry{}, &models.Playlist{},
		&models.TorrentstreamSettings{}, &models.TorrentstreamHistory{}, &models.MediastreamSettings{},
		&models.MediaFiller{}, &models.DebridSettings{}, &models.DummyDebridSettings{}, &models.DebridTorrentItem{},
		&models.PluginData{}, &models.CustomSourceCollection{}, &models.CustomSourceIdentifier{}, &models.MediaMetadataParent{},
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
	for _, s := range db.Schemas(databaseModels()...) {
		n += len(s.Migrations)
	}
	return n
}

func seanimeOwners() []string {
	var out []string
	for _, s := range db.Schemas(databaseModels()...) {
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
	database, err := db.NewDatabaseWithOptions(dir, "seanime", &logger, db.Options{Schemas: db.Schemas(databaseModels()...)})
	require.NoError(t, err)
	t.Cleanup(func() { closeDatabase(database) })

	assert.Equal(t, sqliteSchema(t, old), sqliteSchema(t, database.Gorm()))
	for _, s := range db.Schemas(databaseModels()...) {
		v, err := sqlitex.ModuleVersion(database.Gorm(), s.Module)
		require.NoError(t, err)
		assert.Equal(t, len(s.Migrations), v, s.Module)
	}
	assert.ElementsMatch(t, []string{
		"debrid", "parked/onlinestream", "parked/manga", "parked/torrentclients", "parked/autodownloader", "parked/scanner",
		"library", "settings", "catalog", "releases", "parked/torrentstream", "playback", "extensions",
	}, seanimeOwners(), "one schema per owner of internal/archtest/table_owners.txt with tables in seanime.db")
}

// A seanime.db from the old code, with data, keeps its schema and its rows; only schema_versions
// is added. A second start changes nothing.
func TestSeanimeDBSchemasOnAFileFromTheOldCode(t *testing.T) {
	dir := t.TempDir()
	old := openSeanimeFile(t, filepath.Join(dir, "seanime.db"))
	migrateTheOldWay(t, old)
	for _, row := range []any{
		&models.Settings{BaseModel: models.BaseModel{ID: 1}, Library: &models.LibrarySettings{LibraryPath: "/anime"}},
		&models.Theme{BaseModel: models.BaseModel{ID: 1}},
		&models.LocalFiles{Value: []byte("[]")},
		&models.SilencedMediaEntry{BaseModel: models.BaseModel{ID: 21}},
		&models.AutoSelectProfile{Value: []byte("{}")},
		&models.PluginData{PluginID: "p", Data: []byte("{}")},
		&models.DebridSettings{BaseModel: models.BaseModel{ID: 1}, Provider: "torbox"},
		&models.Playlist{Name: "list"},
	} {
		require.NoError(t, old.Create(row).Error)
	}
	schemaBefore, rowsBefore := sqliteSchema(t, old), tableRowCounts(t, old)

	logger := zerolog.Nop()
	for range 2 {
		database, err := db.NewDatabaseWithOptions(dir, "seanime", &logger, db.Options{Schemas: db.Schemas(databaseModels()...)})
		require.NoError(t, err)
		assert.Equal(t, schemaBefore, sqliteSchema(t, database.Gorm()))
		assert.Equal(t, rowsBefore, tableRowCounts(t, database.Gorm()))
		var versions int
		require.NoError(t, database.Gorm().Raw("SELECT COUNT(*) FROM schema_versions").Scan(&versions).Error)
		assert.Equal(t, seanimeMigrationCount(), versions, "one row per migration of every owner")
		var ok string
		require.NoError(t, database.Gorm().Raw("PRAGMA integrity_check").Scan(&ok).Error)
		assert.Equal(t, "ok", ok)
		closeDatabase(database)
	}
}

func closeDatabase(database *db.Database) {
	if sqlDB, err := database.Gorm().DB(); err == nil {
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
		database, err := db.NewDatabaseWithOptions(dir, "seanime", &logger, db.Options{Schemas: db.Schemas(databaseModels()...)})
		require.NoError(t, err)
		return database
	}

	freshDir := t.TempDir()
	fresh := open(freshDir)
	t.Cleanup(func() { closeDatabase(fresh) })
	want := settingsColumns(t, fresh.Gorm())

	// A file as the first S-20 code left it: settings version 1 with the old model (DEFAULT
	// true on the column), no version 2, a saved row with the option turned off.
	dir := t.TempDir()
	database := open(dir)
	g := database.Gorm()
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
		g := database.Gorm()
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
