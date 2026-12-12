package shared_platform

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"seanime/internal/util/filecache"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#118): the cache layer started a queued update sync that nothing could
// stop, so it kept reading and writing the cache folder after its owner was done with it
// (tests failed with "TempDir RemoveAll cleanup: directory not empty"; the server kept one
// sync per cache layer it ever built). Close must stop that work and wait for it.
func TestCacheLayerCloseStopsTheQueuedUpdateSyncAndWaitsForIt(t *testing.T) {
	dir := t.TempDir()

	// An update queued by an earlier run: the new cache layer syncs it as soon as it starts.
	queued := queuedMediaListUpdate{MediaID: 303, Progress: new(5), UpdatedAt: time.Now()}
	seed, err := filecache.NewCacher(dir)
	require.NoError(t, err)
	require.NoError(t, seed.SetPerm(filecache.NewPermanentBucket(PendingMediaListUpdatesBucket), strconv.Itoa(queued.MediaID), queued))

	started := make(chan struct{})
	returned := make(chan struct{})
	client := &cacheLayerTestClient{
		cacheDir: dir,
		// AniList answers slowly: the sync is still sending when the cache layer is closed.
		progressUpdateHook: func(ctx context.Context) error {
			close(started)
			defer close(returned)
			select {
			case <-ctx.Done():
				time.Sleep(20 * time.Millisecond) // the request takes a moment to give up
				return ctx.Err()
			case <-time.After(10 * time.Second):
				return nil
			}
		},
	}
	cacheLayer := newTestCacheLayer(t, client)

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the queued update sync didn't start")
	}

	closed := make(chan struct{})
	go func() {
		cacheLayer.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close didn't stop the queued update sync")
	}

	// Close waited for the sync: its request had already returned.
	select {
	case <-returned:
	default:
		t.Fatal("Close returned while the queued update sync was still running")
	}

	// Stopping is not a failed attempt: the update stays queued as it was, for the next run.
	got := getQueuedUpdate(t, cacheLayer, queued.MediaID)
	require.Zero(t, got.Attempts)
	require.Nil(t, got.NextAttemptAt)

	// Nothing writes to the folder after Close, so it can be removed.
	require.NoError(t, os.RemoveAll(dir))
	cacheLayer.startQueuedUpdateSync() // background work doesn't start again once closed
	time.Sleep(50 * time.Millisecond)
	_, err = os.Stat(filepath.Join(dir))
	require.True(t, os.IsNotExist(err), "the cache folder was written after Close")
	cacheLayer.Close() // idempotent
}
