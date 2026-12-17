package anilistcache

import (
	"context"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/infrastructure/catalogcache"
	"seanime/internal/util"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCharCacheLayerBehindTheCatalogCache locks the server's configuration since the two-level
// catalog cache (PLAN §8.8): core.NewApp gives the process-wide health state the catalog
// module's cache, and every cache layer built after that is handed out behind it.
//
// What changed against the network-first tests above (they still describe the layer itself,
// which answers everything when no catalog cache is set: mobile/, tests):
//   - a catalog read (an anime, its details, searches, schedules) asked twice reaches AniList
//     once (network first: twice), and the old file cache is neither written nor read for it;
//   - per-user data (collections, viewer, stats, list changes, raw queries) is unchanged: the
//     layer, network first, per user name (#185), with the queued list changes.
func TestCharCacheLayerBehindTheCatalogCache(t *testing.T) {
	cache, err := catalogcache.Open("", zerolog.Nop())
	require.NoError(t, err)
	t.Cleanup(func() { _ = cache.Close() })
	health := NewHealth()
	health.UseCatalogCache(cache)
	assert.Same(t, cache, health.CatalogCache())

	client := newCharClient(t)
	client.animeCollection = charAnimeCollection(charAnimeEntry(21, "from collection"))
	got := NewCacheLayer(health, util.NewRef[anilist.AnilistClient](client))
	t.Cleanup(func() { CloseCacheLayer(got) })
	_, isLayer := got.(*CacheLayer)
	assert.False(t, isLayer, "handed out behind the catalog cache")
	layer, ok := Layer(got)
	require.True(t, ok, "the layer is behind it")
	ctx := context.Background()

	// Catalog reads: cache first.
	for range 2 {
		res, err := got.BaseAnimeByID(ctx, new(21))
		require.NoError(t, err)
		assert.Equal(t, "network", *res.Media.Title.English)
	}
	assert.Equal(t, 1, client.count("BaseAnimeByID"), "the second read comes from the catalog cache")
	assert.Empty(t, bucketKeys(t, layer, BaseAnimeBucket), "the old file cache is not used for catalog data")

	// A failure of a catalog read counts for the AniList health state, as before.
	client.failNext("BaseAnimeByID", errFakeNetworkDown)
	_, err = got.BaseAnimeByID(ctx, new(22))
	assert.ErrorIs(t, err, errFakeNetworkDown)
	assert.Equal(t, 1, health.getRecentFailureCount())

	// Per-user data: the layer, network first, per user name.
	for range 2 {
		_, err = got.AnimeCollection(ctx, new("alice"))
		require.NoError(t, err)
	}
	assert.Equal(t, 2, client.count("AnimeCollection"), "network first, as before")
	assert.Equal(t, []string{"collection-alice"}, bucketKeys(t, layer, AnimeCollectionBucket))

	// A list change still goes through the layer (and its queue while AniList is down).
	_, err = got.UpdateMediaListEntryProgress(ctx, new(21), new(2), nil)
	require.NoError(t, err)
	assert.Equal(t, 1, client.count("UpdateMediaListEntryProgress"))

	// Closing the handed-out client closes the layer behind it.
	CloseCacheLayer(got)
	layer.closeMu.Lock()
	closed := layer.closed
	layer.closeMu.Unlock()
	assert.True(t, closed)

	// Without a catalog cache: the layer itself, as before.
	health.UseCatalogCache(nil)
	plain := NewCacheLayer(health, util.NewRef[anilist.AnilistClient](client))
	t.Cleanup(func() { CloseCacheLayer(plain) })
	_, isLayer = plain.(*CacheLayer)
	assert.True(t, isLayer)
}
