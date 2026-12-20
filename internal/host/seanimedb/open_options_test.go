package seanimedb

import (
	"os"
	"path/filepath"
	"seanime/internal/util"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestOpenAppliesOpenOptions is the regression test for issue #162: seanime.db was opened
// with mattn-style options (`_journal_mode=WAL`, `_busy_timeout=30000`, `_synchronous=NORMAL`)
// that the glebarez/modernc driver ignores, so the database really ran in rollback-journal mode
// (DELETE), with synchronous=FULL and the driver's 5 s busy timeout. Every save then created,
// fsynced and deleted a `-journal` file; on a busy disk one save took over a second.
//
// The options are checked on every connection of the pool, since the driver applies them per
// connection.
func TestOpenAppliesOpenOptions(t *testing.T) {
	dir := t.TempDir()
	database, err := OpenForTests(dir, "open_options", util.NewLogger())
	require.NoError(t, err)
	sqlDB, err := database.Handle().Gorm().DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	// Hold every connection of the pool at once, so each one is checked.
	tx := make([]interface{ Rollback() error }, 0, 3)
	for i := range 3 {
		conn, err := sqlDB.Begin()
		require.NoError(t, err, "connection %d", i)
		tx = append(tx, conn)

		var journalMode string
		require.NoError(t, conn.QueryRow("PRAGMA journal_mode").Scan(&journalMode))
		require.Equal(t, "wal", journalMode, "connection %d: journal mode", i)

		var busyTimeout int
		require.NoError(t, conn.QueryRow("PRAGMA busy_timeout").Scan(&busyTimeout))
		require.Equal(t, 30000, busyTimeout, "connection %d: busy timeout (ms)", i)

		var synchronous int
		require.NoError(t, conn.QueryRow("PRAGMA synchronous").Scan(&synchronous))
		require.Equal(t, 1, synchronous, "connection %d: synchronous (1 = NORMAL)", i)
	}
	for _, conn := range tx {
		require.NoError(t, conn.Rollback())
	}

	// A save in WAL mode leaves no rollback journal behind and writes to the -wal file instead.
	require.NoError(t, database.Handle().Gorm().Exec("CREATE TABLE IF NOT EXISTS t162 (v INTEGER)").Error)
	require.NoError(t, database.Handle().Gorm().Exec("INSERT INTO t162 (v) VALUES (1)").Error)
	_, err = os.Stat(filepath.Join(dir, "open_options.db-journal"))
	require.True(t, os.IsNotExist(err), "no rollback journal expected in WAL mode, stat err: %v", err)
	_, err = os.Stat(filepath.Join(dir, "open_options.db-wal"))
	require.NoError(t, err, "WAL file expected next to the database")
}
