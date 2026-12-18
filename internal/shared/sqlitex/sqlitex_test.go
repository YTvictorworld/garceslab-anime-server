package sqlitex

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestDSNPragmas(t *testing.T) {
	require.Equal(t, "_pragma=journal_mode(WAL)", DSNPragmas(Options{}))
	require.Equal(t,
		"_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(30000)&_pragma=synchronous(NORMAL)",
		DSNPragmas(Options{ForeignKeys: true, BusyTimeout: 30 * time.Second, Synchronous: "NORMAL"}))
}

// TestOpenAppliesThePragmas: the `_pragma=` options are really on (the mattn-style ones would
// be ignored, #177), on a file and in memory.
func TestOpenAppliesThePragmas(t *testing.T) {
	opts := Options{ForeignKeys: true, BusyTimeout: 30 * time.Second, Synchronous: "NORMAL", MaxOpenConns: 4, MaxIdleConns: 2, ConnMaxLifetime: time.Hour}
	for _, path := range []string{filepath.Join(t.TempDir(), "x.db"), Memory} {
		db, err := Open(path, opts)
		require.NoError(t, err)
		var fk, busy, sync int
		var mode string
		require.NoError(t, db.Gorm().Raw("PRAGMA foreign_keys").Scan(&fk).Error)
		require.NoError(t, db.Gorm().Raw("PRAGMA busy_timeout").Scan(&busy).Error)
		require.NoError(t, db.Gorm().Raw("PRAGMA synchronous").Scan(&sync).Error)
		require.NoError(t, db.Gorm().Raw("PRAGMA journal_mode").Scan(&mode).Error)
		require.Equal(t, 1, fk, path)
		require.Equal(t, 30000, busy, path)
		require.Equal(t, 1, sync, path) // NORMAL
		if path != Memory {
			require.Equal(t, "wal", mode) // an in-memory database has no WAL ("memory")
		}
		require.Equal(t, path, db.Path())
		sqlDB, err := db.Gorm().DB()
		require.NoError(t, err)
		if path == Memory {
			require.Equal(t, 1, sqlDB.Stats().MaxOpenConnections)
		} else {
			require.Equal(t, 4, sqlDB.Stats().MaxOpenConnections)
		}
		require.NoError(t, db.Close())
	}
}

// TestForeignKeyCheckFailsWhenDisabled: the mattn-style DSN used by seanime.db is ignored by
// this driver, so foreign keys stay off and the check fails.
func TestForeignKeyCheckFailsWhenDisabled(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "x.db")+"?_foreign_keys=on"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, _ := gdb.DB()
	defer sqlDB.Close()
	require.ErrorIs(t, checkForeignKeys(gdb), ErrForeignKeysDisabled)
}

func TestOpenFailsOnAMissingFolder(t *testing.T) {
	_, err := Open(filepath.Join(t.TempDir(), "missing", "x.db"), Options{ForeignKeys: true})
	require.Error(t, err)
}
