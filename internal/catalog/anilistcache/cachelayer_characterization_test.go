package anilistcache

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/util"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCharCacheLayerKeys locks the cache keys: pointers are read, id lists are sorted, enum
// pointers print their value, nil is "nil", and the parts are joined with "-".
func TestCharCacheLayerKeys(t *testing.T) {
	c := &CacheLayer{}
	var nilInt *int
	var nilString *string
	var nilBool *bool
	tests := []struct {
		params []interface{}
		want   string
	}{
		{[]interface{}{"collection", nil}, "collection-nil"},
		{[]interface{}{new(21)}, "21"},
		{[]interface{}{"mal", new(5)}, "mal-5"},
		{[]interface{}{nilInt, nilString, nilBool}, "nil-nil-nil"},
		{[]interface{}{new("alice"), new(true), new(false)}, "alice-true-false"},
		{[]interface{}{[]*int{new(3), nil, new(1)}}, "1-3"},
		{[]interface{}{[]*string{new("b"), nil, new("a")}}, "a-b"},
		{[]interface{}{"x", []*int{}, "y"}, "x-y"},
		{[]interface{}{new(anilist.MediaSeasonWinter), []*anilist.MediaSort{new(anilist.MediaSortTrendingDesc)}}, "WINTER-[TRENDING_DESC]"},
		{[]interface{}{[]*anilist.MediaStatus(nil)}, "[]"},
		// A nil enum pointer prints "<nil>" (not "nil"); a nil []*string adds nothing.
		{[]interface{}{(*anilist.MediaSeason)(nil), []*string(nil), "x"}, "<nil>-x"},
		{[]interface{}{new(anilist.MediaFormatTv), 7}, "TV-7"},
		// An empty first part disappears: ("", "x") and ("x") share a key.
		{[]interface{}{new(""), "x"}, "x"},
		{[]interface{}{}, ""},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, c.generateCacheKey(tt.params...), fmt.Sprintf("%#v", tt.params))
	}
}

// TestCharCacheLayerNetworkFirst locks the "network first, cache as a fallback" reads.
func TestCharCacheLayerNetworkFirst(t *testing.T) {
	client := newCharClient(t)
	c := newCharCacheLayer(t, client)
	ctx := context.Background()

	// Online: the network answer, written to the cache under the media id.
	res, err := c.BaseAnimeByID(ctx, new(21))
	require.NoError(t, err)
	assert.Equal(t, "network", *res.Media.Title.English)
	got, ok := cached[anilist.BaseAnimeByID](t, c, BaseAnimeBucket, "21")
	require.True(t, ok)
	assert.Equal(t, 21, got.Media.ID)

	// Online but the request fails (one failure doesn't mark AniList down): the cached copy,
	// without an error.
	client.failNext("BaseAnimeByID", errFakeNetworkDown)
	res, err = c.BaseAnimeByID(ctx, new(21))
	require.NoError(t, err)
	assert.Equal(t, 21, res.Media.ID)
	assert.True(t, c.health.IsWorking.Load())
	assert.Equal(t, 1, c.health.getRecentFailureCount())

	// Marked down: the cached copy at once, and one request in the background to see if
	// AniList is back.
	client.down.Store(true)
	c.health.IsWorking.Store(false)
	before := client.count("BaseAnimeByID")
	res, err = c.BaseAnimeByID(ctx, new(21))
	require.NoError(t, err)
	assert.Equal(t, 21, res.Media.ID)
	eventually(t, func() bool { return client.count("BaseAnimeByID") == before+1 }, "background request")

	// Marked down and nothing cached.
	_, err = c.BaseAnimeByID(ctx, new(99))
	assert.EqualError(t, err, "no cached data available")
	// That read sent a background request too. Wait until it has failed and been recorded while
	// AniList is still down: run after the line below, it would succeed and mark AniList working
	// before the next read, or record its failure after the success that clears them. Three
	// failures: the one above and the two background requests.
	eventually(t, func() bool { return client.count("BaseAnimeByID") == before+2 }, "second background request")
	eventually(t, func() bool { return c.health.getRecentFailureCount() == 3 }, "background failures recorded")

	// The background request succeeds: AniList is marked working again and the cache updated.
	client.down.Store(false)
	_, err = c.CompleteAnimeByID(ctx, new(21))
	assert.EqualError(t, err, "no cached data available", "the caller still gets the cache answer")
	eventually(t, c.health.IsWorking.Load, "marked working again")
	eventually(t, func() bool { _, ok := cached[anilist.CompleteAnimeByID](t, c, CompleteAnimeBucket, "21"); return ok }, "background result cached")
	assert.Zero(t, c.health.getRecentFailureCount(), "a success clears the failures")

	// A nil id goes straight to the client, without the cache.
	before = client.count("BaseAnimeByID")
	_, err = c.BaseAnimeByID(ctx, nil)
	require.NoError(t, err)
	assert.Equal(t, before+1, client.count("BaseAnimeByID"))

	// Caching switched off: straight to the network, nothing written, errors as they are.
	c.health.ShouldCache.Store(false)
	_, err = c.BaseAnimeByID(ctx, new(22))
	require.NoError(t, err)
	_, ok = cached[anilist.BaseAnimeByID](t, c, BaseAnimeBucket, "22")
	assert.False(t, ok)
	client.failNext("BaseAnimeByID", errFakeNetworkDown)
	_, err = c.BaseAnimeByID(ctx, new(21))
	assert.ErrorIs(t, err, errFakeNetworkDown, "no cache fallback")
}

// TestCharCacheLayerWorkingState locks when AniList is marked down: 4 failures within 30 s.
// "404", "429" and canceled requests don't count; a success clears them.
func TestCharCacheLayerWorkingState(t *testing.T) {
	c := newCharCacheLayer(t, newCharClient(t))

	for _, ignored := range []error{
		context.Canceled,
		fmt.Errorf("wrapped: %w", context.Canceled),
		errors.New(`{"networkErrors":{"code":404}}`),
		errors.New("HTTP 429 Too Many Requests"),
	} {
		c.checkAndUpdateWorkingState(ignored)
	}
	assert.Zero(t, c.health.getRecentFailureCount())

	for i := 0; i < 3; i++ {
		c.checkAndUpdateWorkingState(errFakeNetworkDown)
	}
	assert.Equal(t, 3, c.health.getRecentFailureCount())
	assert.True(t, c.health.IsWorking.Load(), "3 failures: still working")
	c.checkAndUpdateWorkingState(errFakeNetworkDown)
	assert.False(t, c.health.IsWorking.Load(), "the 4th failure marks AniList down")

	// While down, failures are still counted (at most 50 kept).
	for i := 0; i < 60; i++ {
		c.checkAndUpdateWorkingState(errFakeNetworkDown)
	}
	assert.Equal(t, maxFailureRecords, c.health.getRecentFailureCount())

	c.checkAndUpdateWorkingState(nil)
	assert.True(t, c.health.IsWorking.Load())
	assert.Zero(t, c.health.getRecentFailureCount())

	// Old records are dropped by the periodic cleanup.
	c.health.addFailureRecord(errFakeNetworkDown)
	c.health.failureTrackingMutex.Lock()
	c.health.failureTracking[0].timestamp = c.health.failureTracking[0].timestamp.Add(-2 * failureWindow)
	c.health.failureTrackingMutex.Unlock()
	assert.Zero(t, c.health.getRecentFailureCount(), "outside the window")
	c.health.cleanupOldFailures()
	c.health.failureTrackingMutex.RLock()
	assert.Empty(t, c.health.failureTracking)
	c.health.failureTrackingMutex.RUnlock()

	assert.True(t, isAnilistAuthError(errors.New("GraphQL: Invalid Token")))
	assert.True(t, isAnilistAuthError(errors.New("User not found")))
	assert.False(t, isAnilistAuthError(nil))
	assert.False(t, isAnilistAuthError(errFakeNetworkDown))
}

func charAnimeCollection(entries ...*anilist.AnimeCollection_MediaListCollection_Lists_Entries) *anilist.AnimeCollection {
	return &anilist.AnimeCollection{MediaListCollection: &anilist.AnimeCollection_MediaListCollection{
		Lists: []*anilist.AnimeCollection_MediaListCollection_Lists{{Status: new(anilist.MediaListStatusCurrent), Entries: entries}},
	}}
}

func charAnimeEntry(mediaID int, title string) *anilist.AnimeCollection_MediaListCollection_Lists_Entries {
	return &anilist.AnimeCollection_MediaListCollection_Lists_Entries{
		ID: 100 + mediaID, Status: new(anilist.MediaListStatusCurrent), Progress: new(1),
		Media: &anilist.BaseAnime{ID: mediaID, Title: &anilist.BaseAnime_Title{English: new(title)}},
	}
}

// TestCharCacheLayerCollections locks the collection caches: one key per user name, and the
// media of the user's cached collections answer a single media request when nothing else works.
func TestCharCacheLayerCollections(t *testing.T) {
	client := newCharClient(t)
	client.animeCollection = charAnimeCollection(charAnimeEntry(21, "from collection"))
	client.relations = &anilist.AnimeCollectionWithRelations{MediaListCollection: &anilist.AnimeCollectionWithRelations_MediaListCollection{
		Lists: []*anilist.AnimeCollectionWithRelations_MediaListCollection_Lists{{Entries: []*anilist.AnimeCollectionWithRelations_MediaListCollection_Lists_Entries{
			{Media: &anilist.CompleteAnime{ID: 31, Title: &anilist.CompleteAnime_Title{English: new("from relations")}}},
		}}},
	}}
	client.mangaCollection = &anilist.MangaCollection{MediaListCollection: &anilist.MangaCollection_MediaListCollection{
		Lists: []*anilist.MangaCollection_MediaListCollection_Lists{{Entries: []*anilist.MangaCollection_MediaListCollection_Lists_Entries{
			{Media: &anilist.BaseManga{ID: 40, Title: &anilist.BaseManga_Title{English: new("from manga collection")}}},
		}}},
	}}
	c := newCharCacheLayer(t, client)
	ctx := context.Background()

	_, err := c.AnimeCollection(ctx, new("alice"))
	require.NoError(t, err)
	_, err = c.AnimeCollectionWithRelations(ctx, new("alice"))
	require.NoError(t, err)
	_, err = c.MangaCollection(ctx, new("alice"))
	require.NoError(t, err)
	_, err = c.AnimeCollectionTags(ctx, new("alice"))
	require.NoError(t, err)

	// Every collection is cached under the user name. Regression test for #185: the anime and
	// manga collections had one key ("collection-nil") for every user.
	assert.Equal(t, []string{"collection-alice"}, bucketKeys(t, c, AnimeCollectionBucket))
	assert.Equal(t, []string{"collection-relations-alice"}, bucketKeys(t, c, AnimeCollectionRelationsBucket))
	assert.Equal(t, []string{"collection-alice"}, bucketKeys(t, c, MangaCollectionBucket))
	assert.Equal(t, []string{"collection-tags-alice"}, bucketKeys(t, c, AnimeCollectionTagsBucket))

	// The collection's media are tracked as "in the collection".
	eventually(t, func() bool { _, ok := c.collectionMediaIDs.Get(21); return ok }, "21 tracked")
	eventually(t, func() bool { _, ok := c.collectionMediaIDs.Get(31); return ok }, "31 tracked")
	eventually(t, func() bool { _, ok := c.collectionMediaIDs.Get(40); return ok }, "40 tracked")
	assert.False(t, c.lastCollectionUpdateTime().IsZero())

	// AniList fails: another user doesn't get alice's cached collections (#185).
	client.down.Store(true)
	c.health.IsWorking.Store(false)
	_, err = c.AnimeCollection(ctx, new("bob"))
	assert.EqualError(t, err, "no cached data available", "not alice's anime list")
	_, err = c.MangaCollection(ctx, new("bob"))
	assert.EqualError(t, err, "no cached data available", "not alice's manga list")
	_, err = c.AnimeCollectionTags(ctx, new("bob"))
	assert.EqualError(t, err, "no cached data available", "the tags are per user")
	// While bob is the user asked for, alice's collections don't answer media requests either.
	_, err = c.BaseAnimeByID(ctx, new(21))
	assert.EqualError(t, err, "no cached data available")

	// alice again: her cached collection.
	coll, err := c.AnimeCollection(ctx, new("alice"))
	require.NoError(t, err)
	assert.Equal(t, 21, coll.MediaListCollection.Lists[0].Entries[0].Media.ID)

	// A media request with nothing cached for it is answered from the cached collections of
	// the last user asked for.
	media, err := c.BaseAnimeByID(ctx, new(21))
	require.NoError(t, err)
	assert.Equal(t, "from collection", *media.Media.Title.English)
	// The relations collection is the second fallback. Regression test for #184: it was looked
	// up under the plain collection's key ("collection-nil") while it is cached under
	// "collection-relations-...", so it was never found.
	media, err = c.BaseAnimeByID(ctx, new(31))
	require.NoError(t, err)
	assert.Equal(t, "from relations", *media.Media.Title.English)
	_, err = c.BaseAnimeByID(ctx, new(99))
	assert.EqualError(t, err, "no cached data available")
	manga, err := c.BaseMangaByID(ctx, new(40))
	require.NoError(t, err)
	assert.Equal(t, "from manga collection", *manga.Media.Title.English)
	_, err = c.BaseMangaByID(ctx, new(99))
	assert.Error(t, err)

	// A list change queued while AniList is down patches the user's cached collection.
	res, err := c.UpdateMediaListEntryProgress(ctx, new(21), new(5), new(anilist.MediaListStatusCurrent))
	require.NoError(t, err)
	assert.Equal(t, 121, res.SaveMediaListEntry.ID, "the entry id of alice's cached entry")
	patched, ok := cached[anilist.AnimeCollection](t, c, AnimeCollectionBucket, "collection-alice")
	require.True(t, ok)
	assert.Equal(t, 5, *patched.MediaListCollection.Lists[0].Entries[0].Progress)

	// With caching switched off only the manga fallback is skipped.
	c.health.ShouldCache.Store(false)
	assert.NotNil(t, c.extractBaseAnimeFromCollection(21))
	assert.Nil(t, c.extractBaseMangaFromCollection(40))
}

// TestCharCacheLayerListResults locks the bounded caches of list and search results.
func TestCharCacheLayerListResults(t *testing.T) {
	client := newCharClient(t)
	c := newCharCacheLayer(t, client)
	ctx := context.Background()

	// The ListAnime key includes the tags (regression test for #186: it left them out, so a
	// search with other tags got the cached answer of this one).
	_, err := c.ListAnime(ctx, new(1), new("fake"), new(20), nil, nil, nil, []*string{new("Isekai")}, nil, nil, nil, nil, nil)
	require.NoError(t, err)
	key := c.generateCacheKey(new(1), new("fake"), new(20), []*anilist.MediaSort(nil), []*anilist.MediaStatus(nil), []*string(nil), []*string{new("Isekai")}, (*int)(nil), (*anilist.MediaSeason)(nil), (*int)(nil), (*anilist.MediaFormat)(nil), (*bool)(nil))
	assert.Equal(t, "1-fake-20-[]-[]-Isekai-nil-<nil>-nil-<nil>-nil", key)
	eventually(t, func() bool { _, ok := cached[anilist.ListAnime](t, c, ListAnimeBucket, key); return ok }, "list cached in the background")

	// The ListRecentAnime key leaves out the airing times.
	_, err = c.ListRecentAnime(ctx, new(1), new(20), new(100), new(200), nil)
	require.NoError(t, err)
	eventually(t, func() bool { return len(bucketKeys(t, c, ListRecentAnimeBucket)) == 1 }, "recent cached")

	client.down.Store(true)
	c.health.IsWorking.Store(false)
	_, err = c.ListAnime(ctx, new(1), new("fake"), new(20), nil, nil, nil, []*string{new("Romance"), new("Drama")}, nil, nil, nil, nil, nil)
	assert.EqualError(t, err, "no cached data available", "other tags: not the answer cached for Isekai")
	list, err := c.ListAnime(ctx, new(1), new("fake"), new(20), nil, nil, nil, []*string{new("Isekai")}, nil, nil, nil, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, *list.Page.PageInfo.Total, "the same tags: the cached answer")
	_, err = c.ListRecentAnime(ctx, new(1), new(20), new(300), new(400), nil)
	assert.NoError(t, err, "other airing times: the cached answer")
	_, err = c.ListRecentAnime(ctx, new(2), new(20), nil, nil, nil)
	assert.EqualError(t, err, "no cached data available")
	c.Close() // wait for the background requests while AniList is still "down"
}

// TestCharCacheLayerListResultsAreBounded: at most 10 list answers per kind; the oldest goes.
// These caches are written even with caching switched off.
func TestCharCacheLayerListResultsAreBounded(t *testing.T) {
	client := newCharClient(t)
	c := newCharCacheLayer(t, client)
	ctx := context.Background()

	for page := 1; page <= 11; page++ {
		_, err := c.ListRecentAnime(ctx, new(page), nil, nil, nil, nil)
		require.NoError(t, err)
		want := min(page, maxNonCollectionCacheEntries)
		eventually(t, func() bool {
			_, ok := cached[anilist.ListRecentAnime](t, c, ListRecentAnimeBucket, c.generateCacheKey(new(page), (*int)(nil), (*bool)(nil)))
			return ok && len(bucketKeys(t, c, ListRecentAnimeBucket)) == want
		}, "page "+strconv.Itoa(page)+" cached")
	}
	_, ok := cached[anilist.ListRecentAnime](t, c, ListRecentAnimeBucket, "1-nil-nil")
	assert.False(t, ok, "the oldest answer was dropped")

	c.health.ShouldCache.Store(false)
	_, err := c.SearchBaseManga(ctx, new(1), nil, nil, new("fake"), nil)
	require.NoError(t, err)
	eventually(t, func() bool { return len(bucketKeys(t, c, SearchBaseMangaBucket)) == 1 }, "written with caching off")
}

// TestCharCacheLayerBuckets locks where each read is cached and under which key.
func TestCharCacheLayerBuckets(t *testing.T) {
	client := newCharClient(t)
	c := newCharCacheLayer(t, client)
	ctx := context.Background()
	ids := []*int{new(3), new(2)}

	tests := []struct {
		name   string
		call   func() error
		bucket string
		key    string
	}{
		{"anime by MAL id", func() error { _, err := c.BaseAnimeByMalID(ctx, new(5)); return err }, BaseAnimeMalBucket, "mal-5"},
		{"complete anime", func() error { _, err := c.CompleteAnimeByID(ctx, new(21)); return err }, CompleteAnimeBucket, "21"},
		{"anime details", func() error { _, err := c.AnimeDetailsByID(ctx, new(21)); return err }, AnimeDetailsBucket, "21"},
		{"manga", func() error { _, err := c.BaseMangaByID(ctx, new(40)); return err }, BaseMangaBucket, "40"},
		{"manga details", func() error { _, err := c.MangaDetailsByID(ctx, new(40)); return err }, MangaDetailsBucket, "40"},
		{"manga collection tags", func() error { _, err := c.MangaCollectionTags(ctx, nil); return err }, MangaCollectionTagsBucket, "collection-tags-nil"},
		{"viewer stats", func() error { _, err := c.ViewerStats(ctx); return err }, ViewerStatsBucket, "stats"},
		{"viewer", func() error { _, err := c.GetViewer(ctx); return err }, ViewerBucket, "viewer"},
		{"studio", func() error { _, err := c.StudioDetails(ctx, new(3)); return err }, StudioDetailsBucket, "3"},
		{"schedule", func() error {
			_, err := c.AnimeAiringSchedule(ctx, ids, new(anilist.MediaSeasonWinter), new(2025), new(anilist.MediaSeasonFall), new(2024), new(anilist.MediaSeasonSpring), new(2025))
			return err
		}, AnimeAiringScheduleBucket, "2-3-WINTER-2025-FALL-2024-SPRING-2025"},
		{"schedule of ids", func() error { _, err := c.AnimeAiringScheduleRaw(ctx, ids); return err }, AnimeAiringScheduleRawBucket, "2-3"},
		{"search anime by ids", func() error {
			_, err := c.SearchBaseAnimeByIds(ctx, ids, new(1), new(10), nil, new(true), nil, nil, nil, nil, nil)
			return err
		}, SearchBaseAnimeByIdsBucket, "2-3-1-10-[]-true-[]-<nil>-nil-nil-<nil>"},
		{"list manga", func() error {
			_, err := c.ListManga(ctx, new(1), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, new("JP"), nil)
			return err
		}, ListMangaBucket, "1-nil-nil-[]-[]-nil-nil-nil-<nil>-JP-nil"},
	}
	for _, tt := range tests {
		require.NoError(t, tt.call(), tt.name)
		eventually(t, func() bool { return len(bucketKeys(t, c, tt.bucket)) > 0 }, tt.name+" cached")
		assert.Equal(t, []string{tt.key}, bucketKeys(t, c, tt.bucket), tt.name)
	}

}

// TestCharCacheLayerMutations locks what list changes do to the caches.
func TestCharCacheLayerMutations(t *testing.T) {
	client := newCharClient(t)
	client.animeCollection = charAnimeCollection(charAnimeEntry(21, "x"))
	c := newCharCacheLayer(t, client)
	ctx := context.Background()

	fill := func() {
		t.Helper()
		for _, id := range []int{21, 22} {
			_, err := c.BaseAnimeByID(ctx, new(id))
			require.NoError(t, err)
			_, err = c.AnimeDetailsByID(ctx, new(id))
			require.NoError(t, err)
		}
		_, err := c.AnimeCollection(ctx, nil)
		require.NoError(t, err)
		_, err = c.CustomQuery([]byte(`{"query":"q"}`), nil)
		require.NoError(t, err)
		_, err = c.ListRecentAnime(ctx, new(1), nil, nil, nil, nil)
		require.NoError(t, err)
		eventually(t, func() bool {
			return len(bucketKeys(t, c, CustomQueryBucket)) == 1 && len(bucketKeys(t, c, ListRecentAnimeBucket)) == 1
		}, "caches filled")
		eventually(t, func() bool { _, ok := c.collectionMediaIDs.Get(21); return ok }, "tracking filled")
	}
	sorted := func(bucket string) []string {
		keys := bucketKeys(t, c, bucket)
		sort.Strings(keys)
		return keys
	}

	// A successful change of one entry drops that media's caches, every collection cache and
	// the raw query cache, and forgets which media are in the collection. Lists stay.
	fill()
	_, err := c.UpdateMediaListEntryRepeat(ctx, new(21), new(1))
	require.NoError(t, err)
	assert.Equal(t, []string{"22"}, sorted(BaseAnimeBucket))
	assert.Equal(t, []string{"22"}, sorted(AnimeDetailsBucket))
	assert.Empty(t, bucketKeys(t, c, AnimeCollectionBucket))
	assert.Empty(t, bucketKeys(t, c, CustomQueryBucket))
	assert.Len(t, bucketKeys(t, c, ListRecentAnimeBucket), 1)

	for name, change := range map[string]func() error{
		"entry":    func() error { _, err := c.UpdateMediaListEntry(ctx, new(21), nil, nil, nil, nil, nil); return err },
		"progress": func() error { _, err := c.UpdateMediaListEntryProgress(ctx, new(21), new(2), nil); return err },
	} {
		fill()
		require.NoError(t, change(), name)
		assert.Equal(t, []string{"22"}, sorted(BaseAnimeBucket), name)
		assert.Empty(t, bucketKeys(t, c, AnimeCollectionBucket), name)
	}

	// Deleting an entry (by entry id) drops the collection caches only.
	fill()
	_, err = c.DeleteEntry(ctx, new(121))
	require.NoError(t, err)
	assert.Equal(t, []string{"21", "22"}, sorted(BaseAnimeBucket))
	assert.Empty(t, bucketKeys(t, c, AnimeCollectionBucket))
	assert.Empty(t, bucketKeys(t, c, CustomQueryBucket))

	// A failed change keeps the caches.
	fill()
	client.failNext("UpdateMediaListEntryRepeat", errFakeNetworkDown)
	_, err = c.UpdateMediaListEntryRepeat(ctx, new(21), new(1))
	assert.ErrorIs(t, err, errFakeNetworkDown)
	assert.Equal(t, []string{"21", "22"}, sorted(BaseAnimeBucket))
	assert.NotEmpty(t, bucketKeys(t, c, AnimeCollectionBucket))

	// While AniList is marked down, repeat and delete are refused (entry and progress
	// changes are queued instead; see cachelayer_test.go).
	c.health.IsWorking.Store(false)
	before := client.count("UpdateMediaListEntryRepeat") + client.count("DeleteEntry")
	_, err = c.UpdateMediaListEntryRepeat(ctx, new(21), new(1))
	assert.EqualError(t, err, "anilist cache: API client is not working, mutation operations are not available")
	_, err = c.DeleteEntry(ctx, new(121))
	assert.EqualError(t, err, "anilist cache: API client is not working, mutation operations are not available")
	assert.Equal(t, before, client.count("UpdateMediaListEntryRepeat")+client.count("DeleteEntry"))
	c.health.IsWorking.Store(true)

	// With caching off, nothing is invalidated.
	fill()
	c.health.ShouldCache.Store(false)
	_, err = c.UpdateMediaListEntryRepeat(ctx, new(21), new(1))
	require.NoError(t, err)
	c.health.ShouldCache.Store(true)
	assert.Equal(t, []string{"21", "22"}, sorted(BaseAnimeBucket))
}

// TestCharCacheLayerListChangeForgetsTheCollection: a successful list change also forgets
// which media are in the collection and when it was last fetched.
func TestCharCacheLayerListChangeForgetsTheCollection(t *testing.T) {
	client := newCharClient(t)
	client.animeCollection = charAnimeCollection(charAnimeEntry(21, "x"))
	c := newCharCacheLayer(t, client)
	ctx := context.Background()

	_, err := c.AnimeCollection(ctx, nil)
	require.NoError(t, err)
	// Storing the time is the last thing the tracking does.
	eventually(t, func() bool { return !c.lastCollectionUpdateTime().IsZero() }, "tracked")
	_, tracked := c.collectionMediaIDs.Get(21)
	require.True(t, tracked)

	_, err = c.UpdateMediaListEntryRepeat(ctx, new(21), new(1))
	require.NoError(t, err)
	assert.True(t, c.lastCollectionUpdateTime().IsZero())
	_, tracked = c.collectionMediaIDs.Get(21)
	assert.False(t, tracked)
}

// TestCharCacheLayerCustomQuery: raw queries are cached by their body, in the background,
// and only with caching on.
func TestCharCacheLayerCustomQuery(t *testing.T) {
	client := newCharClient(t)
	c := newCharCacheLayer(t, client)
	body := []byte(`{"query":"query { Viewer { id } }"}`)

	res, err := c.CustomQuery(body, nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"echo": string(body)}, res)
	eventually(t, func() bool { return len(bucketKeys(t, c, CustomQueryBucket)) == 1 }, "cached")
	assert.Equal(t, []string{string(body)}, bucketKeys(t, c, CustomQueryBucket), "the body is the key")

	client.down.Store(true)
	c.health.IsWorking.Store(false)
	res, err = c.CustomQuery(body, nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"echo": string(body)}, res)
	_, err = c.CustomQuery([]byte(`{"query":"other"}`), nil)
	assert.EqualError(t, err, "no cached data available")
	c.Close()

	client2 := newCharClient(t)
	c2 := newCharCacheLayer(t, client2)
	c2.health.ShouldCache.Store(false)
	_, err = c2.CustomQuery(body, nil)
	require.NoError(t, err)
	c2.Close() // wait for the background work
	assert.Empty(t, bucketKeys(t, c2, CustomQueryBucket), "not cached with caching off")
}

// TestCharCacheLayerLifecycle locks the cache layer's life after #148.
func TestCharCacheLayerLifecycle(t *testing.T) {
	client := newCharClient(t)
	ref := util.NewRef[anilist.AnilistClient](client)
	health := NewHealth()
	cl, ok := NewCacheLayer(health, ref).(*CacheLayer)
	require.True(t, ok)
	t.Cleanup(cl.Close)

	// The newest client is the one the process-wide health check uses.
	assert.Same(t, client, health.lastClient().(*charClient))

	// Authentication and cache folder come from the client the reference points to now.
	assert.True(t, cl.IsAuthenticated())
	assert.Equal(t, client.cacheDir, cl.GetCacheDir())
	other := newCharClient(t)
	ref.Set(other)
	assert.Equal(t, other.cacheDir, cl.GetCacheDir())
	ref.Set(client)

	ctx := context.Background()
	cl.Close()
	cl.Close() // more than once is fine
	CloseCacheLayer(cl)

	// After Close, calls still work: what is written while answering still is, background
	// work (list caches, tracking, the "is AniList back?" request) no longer runs.
	_, err := cl.BaseAnimeByID(ctx, new(21))
	require.NoError(t, err)
	_, ok = cached[anilist.BaseAnimeByID](t, cl, BaseAnimeBucket, "21")
	assert.True(t, ok)
	_, err = cl.ListRecentAnime(ctx, new(1), nil, nil, nil, nil)
	require.NoError(t, err)
	assert.Empty(t, bucketKeys(t, cl, ListRecentAnimeBucket))
	assert.Zero(t, client.count("AnimeCollection"), "no collection tracking")
	cl.health.IsWorking.Store(false)
	before := client.count("BaseAnimeByID")
	_, err = cl.BaseAnimeByID(ctx, new(21))
	require.NoError(t, err)
	assert.Equal(t, before, client.count("BaseAnimeByID"), "no background request")
	cl.health.IsWorking.Store(true)

	// If the cache folder can't be used, NewCacheLayer returns the client itself, and
	// CloseCacheLayer does nothing to it.
	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	bad := newCharClient(t)
	bad.cacheDir = filepath.Join(file, "cache")
	got := NewCacheLayer(health, util.NewRef[anilist.AnilistClient](bad))
	assert.Same(t, bad, got.(*charClient))
	CloseCacheLayer(got)
}

// TestNewCacheLayerAcceptsAnotherClientType is the regression test for #190: the last client
// of the process-wide health state was a bare atomic.Value, so once a client of one concrete
// type was given to NewCacheLayer, a client of another concrete type made it panic ("store of
// inconsistently typed value"). Now any client type is accepted, and the health check probes
// the newest one.
func TestNewCacheLayerAcceptsAnotherClientType(t *testing.T) {
	first := newCharCacheLayer(t, newCharClient(t))
	other := &probeClient{AnilistClient: newCharClient(t), err: errFakeNetworkDown} // another type (health_test.go)
	require.NotPanics(t, func() {
		cl := NewCacheLayer(first.health, util.NewRef[anilist.AnilistClient](other))
		t.Cleanup(func() { CloseCacheLayer(cl) })
	})

	first.health.IsWorking.Store(false)
	first.health.check()
	assert.Equal(t, int32(1), other.calls.Load(), "the health check probes the newest client")
	assert.False(t, first.health.IsWorking.Load(), "the probe fails: still down")
}

// A bounded cache write whose generation is older than the last invalidation is skipped
// (boundedCacheSet on its own; the read paths are covered by the tests below).
func TestBoundedCacheWriteAfterInvalidationIsSkipped(t *testing.T) {
	client := newCharClient(t)
	c := newCharCacheLayer(t, client)

	stale := &anilist.BaseAnimeByID{Media: &anilist.BaseAnime{ID: 21}}
	gen := c.mediaCacheGen.Load() // the read sent its request now
	c.invalidateMediaCaches(21)   // the list change
	require.NoError(t, c.boundedCacheSet(gen, BaseAnimeBucket, "21", stale, 21))
	_, ok := cached[anilist.BaseAnimeByID](t, c, BaseAnimeBucket, "21")
	assert.False(t, ok, "the stale copy is not written back")

	// Requested after the change: written.
	require.NoError(t, c.boundedCacheSet(c.mediaCacheGen.Load(), BaseAnimeBucket, "21", stale, 21))
	_, ok = cached[anilist.BaseAnimeByID](t, c, BaseAnimeBucket, "21")
	assert.True(t, ok)
}

// gatedClient holds BaseAnimeByID(21) inside the request until the test releases it: nil
// lets it answer from the fake, an error makes it fail.
type gatedClient struct {
	*charClient
	entered chan struct{}
	release chan error
}

func newGatedCacheLayer(t *testing.T) (*CacheLayer, *gatedClient) {
	t.Helper()
	g := &gatedClient{charClient: newCharClient(t), entered: make(chan struct{}), release: make(chan error)}
	cl, ok := NewCacheLayer(NewHealth(), util.NewRef[anilist.AnilistClient](g)).(*CacheLayer)
	require.True(t, ok)
	t.Cleanup(cl.Close)
	return cl, g
}

func (g *gatedClient) BaseAnimeByID(ctx context.Context, id *int, interceptors ...clientv2.RequestInterceptor) (*anilist.BaseAnimeByID, error) {
	if id != nil && *id == 21 {
		g.entered <- struct{}{}
		if err := <-g.release; err != nil {
			return nil, err
		}
	}
	return g.charClient.BaseAnimeByID(ctx, id, interceptors...)
}

// waitEntered waits until the gated request is in flight.
func (g *gatedClient) waitEntered(t *testing.T) {
	t.Helper()
	select {
	case <-g.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the request was not sent")
	}
}

// Regression test (#226 review): a media read whose request is in flight when a list change
// invalidates that media must not put its (stale) answer in the cache, neither with the
// network-first write nor with the bounded write in the background. Before, the generation was
// read after the request returned, and the network-first write wasn't checked at all.
func TestMediaReadInFlightDuringListChangeIsNotCached(t *testing.T) {
	c, g := newGatedCacheLayer(t)
	ctx := context.Background()

	done := make(chan error, 1)
	go func() {
		_, err := c.BaseAnimeByID(ctx, new(21))
		done <- err
	}()
	g.waitEntered(t)

	// The user marks an episode watched while the read waits for AniList.
	_, err := c.UpdateMediaListEntryProgress(ctx, new(21), new(3), nil)
	require.NoError(t, err)

	g.release <- nil // the old answer lands now
	require.NoError(t, <-done)
	c.Close() // waits for the background cache writes

	_, ok := cached[anilist.BaseAnimeByID](t, c, BaseAnimeBucket, "21")
	assert.False(t, ok, "the answer requested before the list change is not cached")
}

// Same with AniList marked down: the background request that checks whether AniList is back
// must not cache its answer when the media was invalidated while it was in flight.
func TestMediaProbeInFlightDuringInvalidationIsNotCached(t *testing.T) {
	c, g := newGatedCacheLayer(t)
	ctx := context.Background()
	require.NoError(t, c.fileCacher.SetPerm(c.buckets[BaseAnimeBucket], "21",
		&anilist.BaseAnimeByID{Media: &anilist.BaseAnime{ID: 21, Title: &anilist.BaseAnime_Title{English: new("cached")}}}))
	c.health.IsWorking.Store(false)

	res, err := c.BaseAnimeByID(ctx, new(21))
	require.NoError(t, err)
	assert.Equal(t, "cached", *res.Media.Title.English)
	g.waitEntered(t) // the background request is in flight

	c.invalidateMediaCaches(21) // e.g. the queued list change is sent now

	g.release <- nil
	c.Close()

	_, ok := cached[anilist.BaseAnimeByID](t, c, BaseAnimeBucket, "21")
	assert.False(t, ok, "the background answer requested before the invalidation is not cached")
}

// With AniList marked down, the copy a read got from the cache is not written back: in the
// background, after a fresher write, it replaced it with the older copy.
func TestMediaReadFromCacheIsNotWrittenBack(t *testing.T) {
	c, g := newGatedCacheLayer(t)
	ctx := context.Background()
	bucket := c.buckets[BaseAnimeBucket]
	require.NoError(t, c.fileCacher.SetPerm(bucket, "21",
		&anilist.BaseAnimeByID{Media: &anilist.BaseAnime{ID: 21, Title: &anilist.BaseAnime_Title{English: new("old")}}}))
	c.health.IsWorking.Store(false)

	// Holding the lock that cache writes of media take keeps a background write from running
	// before the fresher copy below is in place.
	c.mediaCacheMu.Lock()
	res, err := c.BaseAnimeByID(ctx, new(21))
	require.NoError(t, err)
	assert.Equal(t, "old", *res.Media.Title.English)
	g.waitEntered(t)
	require.NoError(t, c.fileCacher.SetPerm(bucket, "21",
		&anilist.BaseAnimeByID{Media: &anilist.BaseAnime{ID: 21, Title: &anilist.BaseAnime_Title{English: new("newer")}}}))
	c.mediaCacheMu.Unlock()

	g.release <- errFakeNetworkDown // the background request fails: it writes nothing
	c.Close()

	got, ok := cached[anilist.BaseAnimeByID](t, c, BaseAnimeBucket, "21")
	require.True(t, ok)
	assert.Equal(t, "newer", *got.Media.Title.English, "the older copy read from the cache is not written back")
}
