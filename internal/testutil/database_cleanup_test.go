package testutil

import (
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestNewDatabaseCleanupWaitsForRunningSave is a regression test for issue #162: a save still
// running in the background when a test ends (the playlist saves from a goroutine) must finish
// before t.TempDir is removed. Otherwise the folder is deleted under SQLite in the middle of the
// write, which showed up as "disk I/O error (5898)". sql.DB.Close alone doesn't wait for it.
func TestNewDatabaseCleanupWaitsForRunningSave(t *testing.T) {
	var (
		dataDir   string
		committed atomic.Bool
		commitErr atomic.Value
	)

	t.Run("test that ends during a save", func(t *testing.T) {
		env := NewTestEnv(t)
		dataDir = env.DataDir
		database := env.NewDatabase("cleanup-wait")
		sqlDB, err := database.Handle().Gorm().DB()
		require.NoError(t, err)
		_, err = sqlDB.Exec("CREATE TABLE t162 (v INTEGER)")
		require.NoError(t, err)

		tx, err := sqlDB.Begin()
		require.NoError(t, err)
		_, err = tx.Exec("INSERT INTO t162 (v) VALUES (1)")
		require.NoError(t, err)

		go func() {
			// The save is still running when the test returns.
			time.Sleep(300 * time.Millisecond)
			if err := tx.Commit(); err != nil {
				commitErr.Store(err)
			}
			committed.Store(true)
		}()
	})

	require.True(t, committed.Load(), "the cleanup returned before the running save finished")
	require.Nil(t, commitErr.Load(), "the save failed")
	_, err := os.Stat(dataDir)
	require.True(t, os.IsNotExist(err), "the temp dir is still removed afterwards, stat err: %v", err)
}
