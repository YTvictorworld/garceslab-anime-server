package host

import (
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
	for _, owner := range seanimeOwners() {
		v, err := sqlitex.ModuleVersion(database.Gorm(), owner)
		require.NoError(t, err)
		assert.Equal(t, 1, v, owner)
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
		assert.Equal(t, len(seanimeOwners()), versions, "one row per owner")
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
