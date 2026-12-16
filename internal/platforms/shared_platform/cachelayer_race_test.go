package shared_platform

import (
	"context"
	"sync"
	"testing"
	"time"

	"seanime/internal/modules/catalog/contracts/anilist"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime: fetching a collection updates the "collection last fetched" time from a
// background goroutine, while a list update clears it (invalidateCollectionCaches). Both wrote
// a plain time.Time, a data race that `go test -race` reports.
func TestCacheLayerCollectionTrackingAndInvalidationAreRaceFree(t *testing.T) {
	client := &cacheLayerTestClient{
		cacheDir:        t.TempDir(),
		animeCollection: newTestAnimeCollection(101, 321, anilist.MediaListStatusCurrent, 2),
	}
	cacheLayer := newTestCacheLayer(t, client)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			_, err := cacheLayer.AnimeCollection(context.Background(), new("user"))
			require.NoError(t, err)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			cacheLayer.invalidateCollectionCaches()
		}
	}()
	wg.Wait()

	// A fetch after the last invalidation tracks the collection again.
	_, err := cacheLayer.AnimeCollection(context.Background(), new("user"))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		_, ok := cacheLayer.collectionMediaIDs.Get(101)
		return ok
	}, 5*time.Second, time.Millisecond)
}
