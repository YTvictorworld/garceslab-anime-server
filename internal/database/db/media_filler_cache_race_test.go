package db_test

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Regression test: the cache of the media fillers was a field read and written without a lock, so
// a request asking whether an episode is a filler (the episode lists) raced with a save of new
// filler data (which empties the cache). With go test -race this test fails on the code before
// the fix.
func TestMediaFillerCacheConcurrentReadsAndSaves(t *testing.T) {
	database := newSettingsTestDatabase(t)
	require.NoError(t, database.InsertMediaFiller("animefillerlist", 1, "one", time.Unix(0, 0), []string{"3"}))

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 30; j++ {
				if item, ok := database.GetMediaFillerItem(1); !ok || item.Slug != "one" {
					t.Errorf("GetMediaFillerItem(1) = %+v, %v; want the saved filler", item, ok)
					return
				}
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				if err := database.InsertMediaFiller("animefillerlist", 2, "two", time.Unix(0, 0), []string{"5"}); err != nil {
					t.Errorf("InsertMediaFiller: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
}
