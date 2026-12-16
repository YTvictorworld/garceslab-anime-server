package shared_platform

import (
	"context"
	"errors"
	"seanime/internal/api/anilist"
	"seanime/internal/util"
	"seanime/internal/util/filecache"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// Characterization tests (refactor step S-17b, which moves this package into the catalog
// module): they lock what the cache layer and the shared platform helpers do today, right or
// wrong. The AniList client is an in-memory fake; nothing talks to the network.

var errFakeNetworkDown = errors.New("fake network down")

// charClient is an in-memory AniList client. Every call is counted by method name. When down
// is set, every call fails with errFakeNetworkDown.
//
// BaseAnimeByID(1) always fails: the package's process-wide health check (started in init)
// calls BaseAnimeByID(1) every 10 s on the last client given to NewCacheLayer while AniList is
// marked down, and marks it working again if that succeeds. Failing it keeps a test that marks
// AniList down from being switched back in the middle (a known leftover of #148).
type charClient struct {
	anilist.AnilistClient

	cacheDir string
	down     atomic.Bool

	mu              sync.Mutex
	calls           map[string]int
	animeCollection *anilist.AnimeCollection
	mangaCollection *anilist.MangaCollection
	relations       *anilist.AnimeCollectionWithRelations
	schedule        *anilist.AnimeAiringSchedule
	scheduleRaw     *anilist.AnimeAiringScheduleRaw
	scheduleIDs     [][]int
	scheduleRawIDs  [][]int
	scheduleSeasons []string
	nextErr         map[string]error // returned once by the next call of that method, then cleared
}

func newCharClient(t *testing.T) *charClient {
	return &charClient{cacheDir: t.TempDir(), calls: map[string]int{}, nextErr: map[string]error{}}
}

func (c *charClient) record(name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls[name]++
	if err := c.nextErr[name]; err != nil {
		delete(c.nextErr, name)
		return err
	}
	if c.down.Load() {
		return errFakeNetworkDown
	}
	return nil
}

func (c *charClient) count(name string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls[name]
}

// failNext makes the next call of that method fail. (Per method: the cache layer's background
// work calls other methods at any time.)
func (c *charClient) failNext(name string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextErr[name] = err
}

func (c *charClient) IsAuthenticated() bool { return true }
func (c *charClient) GetCacheDir() string   { return c.cacheDir }

func (c *charClient) BaseAnimeByID(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.BaseAnimeByID, error) {
	if id != nil && *id == 1 {
		return nil, errors.New("fake: media 1 is never available")
	}
	if err := c.record("BaseAnimeByID"); err != nil {
		return nil, err
	}
	if id == nil {
		return &anilist.BaseAnimeByID{}, nil
	}
	return &anilist.BaseAnimeByID{Media: &anilist.BaseAnime{ID: *id, Title: &anilist.BaseAnime_Title{English: new("network")}}}, nil
}

func (c *charClient) BaseAnimeByMalID(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.BaseAnimeByMalID, error) {
	if err := c.record("BaseAnimeByMalID"); err != nil {
		return nil, err
	}
	return &anilist.BaseAnimeByMalID{Media: &anilist.BaseAnime{ID: 1000 + *id}}, nil
}

func (c *charClient) CompleteAnimeByID(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.CompleteAnimeByID, error) {
	if err := c.record("CompleteAnimeByID"); err != nil {
		return nil, err
	}
	return &anilist.CompleteAnimeByID{Media: &anilist.CompleteAnime{ID: *id}}, nil
}

func (c *charClient) AnimeDetailsByID(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.AnimeDetailsByID, error) {
	if err := c.record("AnimeDetailsByID"); err != nil {
		return nil, err
	}
	return &anilist.AnimeDetailsByID{Media: &anilist.AnimeDetailsById_Media{SiteURL: new("details")}}, nil
}

func (c *charClient) BaseMangaByID(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.BaseMangaByID, error) {
	if err := c.record("BaseMangaByID"); err != nil {
		return nil, err
	}
	return &anilist.BaseMangaByID{Media: &anilist.BaseManga{ID: *id}}, nil
}

func (c *charClient) MangaDetailsByID(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.MangaDetailsByID, error) {
	if err := c.record("MangaDetailsByID"); err != nil {
		return nil, err
	}
	return &anilist.MangaDetailsByID{Media: &anilist.MangaDetailsById_Media{SiteURL: new("details")}}, nil
}

func (c *charClient) AnimeCollection(_ context.Context, _ *string, _ ...clientv2.RequestInterceptor) (*anilist.AnimeCollection, error) {
	if err := c.record("AnimeCollection"); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.animeCollection, nil
}

func (c *charClient) AnimeCollectionTags(_ context.Context, userName *string, _ ...clientv2.RequestInterceptor) (*anilist.AnimeCollectionTags, error) {
	if err := c.record("AnimeCollectionTags"); err != nil {
		return nil, err
	}
	return &anilist.AnimeCollectionTags{MediaListCollection: &anilist.AnimeCollectionTags_MediaListCollection{}}, nil
}

func (c *charClient) AnimeCollectionWithRelations(_ context.Context, _ *string, _ ...clientv2.RequestInterceptor) (*anilist.AnimeCollectionWithRelations, error) {
	if err := c.record("AnimeCollectionWithRelations"); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.relations, nil
}

func (c *charClient) MangaCollection(_ context.Context, _ *string, _ ...clientv2.RequestInterceptor) (*anilist.MangaCollection, error) {
	if err := c.record("MangaCollection"); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mangaCollection, nil
}

func (c *charClient) MangaCollectionTags(_ context.Context, _ *string, _ ...clientv2.RequestInterceptor) (*anilist.MangaCollectionTags, error) {
	if err := c.record("MangaCollectionTags"); err != nil {
		return nil, err
	}
	return &anilist.MangaCollectionTags{}, nil
}

func (c *charClient) ListAnime(_ context.Context, page *int, _ *string, _ *int, _ []*anilist.MediaSort, _ []*anilist.MediaStatus, _ []*string, tags []*string, _ *int, _ *anilist.MediaSeason, _ *int, _ *anilist.MediaFormat, _ *bool, _ ...clientv2.RequestInterceptor) (*anilist.ListAnime, error) {
	if err := c.record("ListAnime"); err != nil {
		return nil, err
	}
	total := len(tags)
	return &anilist.ListAnime{Page: &anilist.ListAnime_Page{PageInfo: &anilist.ListAnime_Page_PageInfo{Total: &total, CurrentPage: page}}}, nil
}

func (c *charClient) ListRecentAnime(_ context.Context, page *int, _ *int, _ *int, _ *int, _ *bool, _ ...clientv2.RequestInterceptor) (*anilist.ListRecentAnime, error) {
	if err := c.record("ListRecentAnime"); err != nil {
		return nil, err
	}
	return &anilist.ListRecentAnime{Page: &anilist.ListRecentAnime_Page{PageInfo: &anilist.ListRecentAnime_Page_PageInfo{CurrentPage: page}}}, nil
}

func (c *charClient) SearchBaseAnimeByIds(_ context.Context, _ []*int, page *int, _ *int, _ []*anilist.MediaStatus, _ *bool, _ []*anilist.MediaSort, _ *anilist.MediaSeason, _ *int, _ *string, _ *anilist.MediaFormat, _ ...clientv2.RequestInterceptor) (*anilist.SearchBaseAnimeByIds, error) {
	if err := c.record("SearchBaseAnimeByIds"); err != nil {
		return nil, err
	}
	return &anilist.SearchBaseAnimeByIds{Page: &anilist.SearchBaseAnimeByIds_Page{}}, nil
}

func (c *charClient) SearchBaseManga(_ context.Context, _ *int, _ *int, _ []*anilist.MediaSort, _ *string, _ []*anilist.MediaStatus, _ ...clientv2.RequestInterceptor) (*anilist.SearchBaseManga, error) {
	if err := c.record("SearchBaseManga"); err != nil {
		return nil, err
	}
	return &anilist.SearchBaseManga{Page: &anilist.SearchBaseManga_Page{}}, nil
}

func (c *charClient) ListManga(_ context.Context, _ *int, _ *string, _ *int, _ []*anilist.MediaSort, _ []*anilist.MediaStatus, _ []*string, _ []*string, _ *int, _ *string, _ *string, _ *anilist.MediaFormat, _ *string, _ *bool, _ ...clientv2.RequestInterceptor) (*anilist.ListManga, error) {
	if err := c.record("ListManga"); err != nil {
		return nil, err
	}
	return &anilist.ListManga{Page: &anilist.ListManga_Page{}}, nil
}

func (c *charClient) ViewerStats(_ context.Context, _ ...clientv2.RequestInterceptor) (*anilist.ViewerStats, error) {
	if err := c.record("ViewerStats"); err != nil {
		return nil, err
	}
	return &anilist.ViewerStats{Viewer: &anilist.ViewerStats_Viewer{}}, nil
}

func (c *charClient) GetViewer(_ context.Context, _ ...clientv2.RequestInterceptor) (*anilist.GetViewer, error) {
	if err := c.record("GetViewer"); err != nil {
		return nil, err
	}
	return &anilist.GetViewer{Viewer: &anilist.GetViewer_Viewer{Name: "fake-user"}}, nil
}

func (c *charClient) StudioDetails(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.StudioDetails, error) {
	if err := c.record("StudioDetails"); err != nil {
		return nil, err
	}
	return &anilist.StudioDetails{Studio: &anilist.StudioDetails_Studio{ID: *id}}, nil
}

func (c *charClient) AnimeAiringSchedule(_ context.Context, ids []*int, season *anilist.MediaSeason, seasonYear *int, previousSeason *anilist.MediaSeason, previousSeasonYear *int, nextSeason *anilist.MediaSeason, nextSeasonYear *int, _ ...clientv2.RequestInterceptor) (*anilist.AnimeAiringSchedule, error) {
	if err := c.record("AnimeAiringSchedule"); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.scheduleIDs = append(c.scheduleIDs, derefIDs(ids))
	c.scheduleSeasons = append(c.scheduleSeasons,
		string(*season)+" "+strconv.Itoa(*seasonYear)+" "+string(*previousSeason)+" "+strconv.Itoa(*previousSeasonYear)+" "+string(*nextSeason)+" "+strconv.Itoa(*nextSeasonYear))
	if c.schedule == nil {
		return &anilist.AnimeAiringSchedule{}, nil
	}
	return c.schedule, nil
}

func (c *charClient) AnimeAiringScheduleRaw(_ context.Context, ids []*int, _ ...clientv2.RequestInterceptor) (*anilist.AnimeAiringScheduleRaw, error) {
	if err := c.record("AnimeAiringScheduleRaw"); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.scheduleRawIDs = append(c.scheduleRawIDs, derefIDs(ids))
	if c.scheduleRaw == nil {
		return &anilist.AnimeAiringScheduleRaw{}, nil
	}
	return c.scheduleRaw, nil
}

func (c *charClient) UpdateMediaListEntry(_ context.Context, mediaID *int, _ *anilist.MediaListStatus, _ *int, _ *int, _ *anilist.FuzzyDateInput, _ *anilist.FuzzyDateInput, _ ...clientv2.RequestInterceptor) (*anilist.UpdateMediaListEntry, error) {
	if err := c.record("UpdateMediaListEntry"); err != nil {
		return nil, err
	}
	return &anilist.UpdateMediaListEntry{SaveMediaListEntry: &anilist.UpdateMediaListEntry_SaveMediaListEntry{ID: 500 + *mediaID}}, nil
}

func (c *charClient) UpdateMediaListEntryProgress(_ context.Context, mediaID *int, _ *int, _ *anilist.MediaListStatus, _ ...clientv2.RequestInterceptor) (*anilist.UpdateMediaListEntryProgress, error) {
	if err := c.record("UpdateMediaListEntryProgress"); err != nil {
		return nil, err
	}
	return &anilist.UpdateMediaListEntryProgress{SaveMediaListEntry: &anilist.UpdateMediaListEntryProgress_SaveMediaListEntry{ID: 500 + *mediaID}}, nil
}

func (c *charClient) UpdateMediaListEntryRepeat(_ context.Context, mediaID *int, _ *int, _ ...clientv2.RequestInterceptor) (*anilist.UpdateMediaListEntryRepeat, error) {
	if err := c.record("UpdateMediaListEntryRepeat"); err != nil {
		return nil, err
	}
	return &anilist.UpdateMediaListEntryRepeat{SaveMediaListEntry: &anilist.UpdateMediaListEntryRepeat_SaveMediaListEntry{ID: 500 + *mediaID}}, nil
}

func (c *charClient) DeleteEntry(_ context.Context, _ *int, _ ...clientv2.RequestInterceptor) (*anilist.DeleteEntry, error) {
	if err := c.record("DeleteEntry"); err != nil {
		return nil, err
	}
	return &anilist.DeleteEntry{DeleteMediaListEntry: &anilist.DeleteEntry_DeleteMediaListEntry{Deleted: new(true)}}, nil
}

func (c *charClient) CustomQuery(body []byte, _ *zerolog.Logger, _ ...string) (interface{}, error) {
	if err := c.record("CustomQuery"); err != nil {
		return nil, err
	}
	return map[string]interface{}{"echo": string(body)}, nil
}

func derefIDs(ids []*int) []int {
	ret := make([]int, 0, len(ids))
	for _, id := range ids {
		ret = append(ret, *id)
	}
	return ret
}

// boxedClient wraps every fake client these tests give to NewCacheLayer. NewCacheLayer stores
// the client in the package's AnilistClient (an atomic.Value, read by the health check), and
// an atomic.Value panics when a later Store has another concrete type: with two fake types
// in one test process, the second NewCacheLayer would panic. One wrapper type for all of them
// avoids that (see TestCharNewCacheLayerPanicsOnAnotherClientType).
type boxedClient struct{ anilist.AnilistClient }

// newCharCacheLayer builds a cache layer over the fake, online and with caching on, and closes
// it (stopping its background work) when the test ends.
func newCharCacheLayer(t *testing.T, client *charClient) *CacheLayer {
	t.Helper()
	ShouldCache.Store(true)
	IsWorking.Store(true)
	clearFailureTracking()

	cl, ok := NewCacheLayer(util.NewRef[anilist.AnilistClient](&boxedClient{client})).(*CacheLayer)
	require.True(t, ok)
	t.Cleanup(func() {
		cl.Close()
		ShouldCache.Store(true)
		IsWorking.Store(true)
		clearFailureTracking()
	})
	return cl
}

// cached reads one entry of a cache bucket.
func cached[T any](t *testing.T, c *CacheLayer, bucket string, key string) (*T, bool) {
	t.Helper()
	var out T
	found, err := c.fileCacher.GetPerm(c.buckets[bucket], key, &out)
	require.NoError(t, err)
	if !found {
		return nil, false
	}
	return &out, true
}

// bucketKeys lists the keys of a cache bucket.
func bucketKeys(t *testing.T, c *CacheLayer, bucket string) []string {
	t.Helper()
	all, err := filecache.GetAll[interface{}](c.fileCacher, filecache.NewBucket(bucket, 0))
	require.NoError(t, err)
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	return keys
}

// eventually waits for cond (background work of the cache layer).
func eventually(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	require.Eventually(t, cond, 5*time.Second, 5*time.Millisecond, msg)
}
