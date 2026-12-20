package db_bridge

import (
	"seanime/internal/releases/localfile"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// Regression test: the local files cache was two package variables read and written without a
// lock. The library, continuity and the TV read the local files while a scan or an edit saves
// them, in other requests; run with -race, this test failed before the cache got its lock.
func TestLocalFilesCacheConcurrentReadsAndSaves(t *testing.T) {
	database, err := testutil.OpenDatabase(t.TempDir(), "local_files_race", util.NewLogger())
	require.NoError(t, err)

	first, err := InsertLocalFiles(database, []*localfile.LocalFile{})
	require.NoError(t, err)
	require.Empty(t, first)

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(3)
		go func() {
			defer wg.Done()
			_, _, err := GetLocalFiles(database)
			require.NoError(t, err)
		}()
		go func() {
			defer wg.Done()
			_, err := InsertLocalFiles(database, []*localfile.LocalFile{})
			require.NoError(t, err)
		}()
		go func() {
			defer wg.Done()
			_, err := SaveLocalFiles(database, 1, []*localfile.LocalFile{})
			require.NoError(t, err)
		}()
	}
	wg.Wait()

	_, id, err := GetLocalFiles(database)
	require.NoError(t, err)
	require.NotZero(t, id)
}
