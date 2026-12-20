package anilist_platform

import (
	"context"
	"errors"
	"os"
	"seanime/internal/catalog/anilistcache"
	"seanime/internal/catalog/customsource"
	"seanime/internal/events"
	"seanime/internal/hook"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	"seanime/internal/modules/catalog/infrastructure/catalogcache"
	extbank "seanime/internal/modules/extensions/application/bank"
	extension "seanime/internal/modules/extensions/contracts"
	hibikecustomsource "seanime/internal/modules/extensions/contracts/hibike/customsource"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"sync"
	"testing"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/rs/zerolog"
)

// Characterization tests (refactor step S-17b, which moves this package into the catalog
// module): they lock what the AniList platform does today, right or wrong. AniList is an
// in-memory fake (platClient) and custom sources are a fake extension; nothing talks to the
// network.

func TestMain(m *testing.M) {
	// The cache layer sends toasts through the global event manager (nil in tests) when its
	// process-wide health check or an invalid token changes the AniList state. Set it once,
	// before any goroutine reads it.
	events.GlobalWSEventManager = &events.GlobalWSEventManagerWrapper{}
	os.Exit(m.Run())
}

var errFake = errors.New("fake AniList error")

type progressCall struct {
	MediaID  int
	Progress int
	Status   anilist.MediaListStatus
}

type entryCall struct {
	MediaID  int
	Status   *anilist.MediaListStatus
	ScoreRaw *int
	Progress *int
}

// platClient is an in-memory AniList client that records the calls the platform makes.
type platClient struct {
	anilist.AnilistClient

	cacheDir string

	mu              sync.Mutex
	calls           map[string]int
	userNames       []*string
	entryCalls      []entryCall
	progressCalls   []progressCall
	repeatCalls     [][2]int
	deleteCalls     []int
	animeCollection *anilist.AnimeCollection
	mangaCollection *anilist.MangaCollection
	failing         map[string]error
}

func newPlatClient(t *testing.T) *platClient {
	return &platClient{cacheDir: t.TempDir(), calls: map[string]int{}, failing: map[string]error{}}
}

func (c *platClient) record(name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls[name]++
	return c.failing[name]
}

func (c *platClient) count(name string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls[name]
}

func (c *platClient) fail(name string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.failing[name] = err
}

func (c *platClient) IsAuthenticated() bool { return true }
func (c *platClient) GetCacheDir() string   { return c.cacheDir }

func (c *platClient) BaseAnimeByID(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.BaseAnimeByID, error) {
	if id != nil && *id == 1 {
		// See anilistcache's charClient: keeps the process-wide health check from
		// switching AniList back to "working" during a test.
		return nil, errors.New("fake: media 1 is never available")
	}
	if err := c.record("BaseAnimeByID"); err != nil {
		return nil, err
	}
	return &anilist.BaseAnimeByID{Media: &anilist.BaseAnime{ID: *id, Title: &anilist.BaseAnime_Title{English: new("AniList")}}}, nil
}

func (c *platClient) BaseAnimeByMalID(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.BaseAnimeByMalID, error) {
	if err := c.record("BaseAnimeByMalID"); err != nil {
		return nil, err
	}
	return &anilist.BaseAnimeByMalID{Media: &anilist.BaseAnime{ID: 1000 + *id}}, nil
}

func (c *platClient) AnimeDetailsByID(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.AnimeDetailsByID, error) {
	if err := c.record("AnimeDetailsByID"); err != nil {
		return nil, err
	}
	return &anilist.AnimeDetailsByID{Media: &anilist.AnimeDetailsById_Media{SiteURL: new("anilist details")}}, nil
}

func (c *platClient) CompleteAnimeByID(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.CompleteAnimeByID, error) {
	if err := c.record("CompleteAnimeByID"); err != nil {
		return nil, err
	}
	return &anilist.CompleteAnimeByID{Media: &anilist.CompleteAnime{ID: *id}}, nil
}

func (c *platClient) BaseMangaByID(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.BaseMangaByID, error) {
	if err := c.record("BaseMangaByID"); err != nil {
		return nil, err
	}
	return &anilist.BaseMangaByID{Media: &anilist.BaseManga{ID: *id}}, nil
}

func (c *platClient) MangaDetailsByID(_ context.Context, _ *int, _ ...clientv2.RequestInterceptor) (*anilist.MangaDetailsByID, error) {
	if err := c.record("MangaDetailsByID"); err != nil {
		return nil, err
	}
	return &anilist.MangaDetailsByID{Media: &anilist.MangaDetailsById_Media{SiteURL: new("anilist manga details")}}, nil
}

func (c *platClient) StudioDetails(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.StudioDetails, error) {
	if err := c.record("StudioDetails"); err != nil {
		return nil, err
	}
	return &anilist.StudioDetails{Studio: &anilist.StudioDetails_Studio{ID: *id}}, nil
}

func (c *platClient) ViewerStats(_ context.Context, _ ...clientv2.RequestInterceptor) (*anilist.ViewerStats, error) {
	if err := c.record("ViewerStats"); err != nil {
		return nil, err
	}
	return &anilist.ViewerStats{}, nil
}

func (c *platClient) AnimeCollection(_ context.Context, userName *string, _ ...clientv2.RequestInterceptor) (*anilist.AnimeCollection, error) {
	if err := c.record("AnimeCollection"); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.userNames = append(c.userNames, userName)
	// A fresh copy each time, as from the network.
	return c.animeCollection.Copy(), nil
}

func (c *platClient) AnimeCollectionWithRelations(_ context.Context, userName *string, _ ...clientv2.RequestInterceptor) (*anilist.AnimeCollectionWithRelations, error) {
	if err := c.record("AnimeCollectionWithRelations"); err != nil {
		return nil, err
	}
	return &anilist.AnimeCollectionWithRelations{}, nil
}

func (c *platClient) MangaCollection(_ context.Context, userName *string, _ ...clientv2.RequestInterceptor) (*anilist.MangaCollection, error) {
	if err := c.record("MangaCollection"); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.userNames = append(c.userNames, userName)
	cp := *c.mangaCollection
	mlc := *cp.MediaListCollection
	mlc.Lists = nil
	for _, l := range c.mangaCollection.MediaListCollection.Lists {
		lc := *l
		lc.Entries = append([]*anilist.MangaCollection_MediaListCollection_Lists_Entries(nil), l.Entries...)
		mlc.Lists = append(mlc.Lists, &lc)
	}
	cp.MediaListCollection = &mlc
	return &cp, nil
}

func (c *platClient) AnimeAiringSchedule(_ context.Context, ids []*int, _ *anilist.MediaSeason, _ *int, _ *anilist.MediaSeason, _ *int, _ *anilist.MediaSeason, _ *int, _ ...clientv2.RequestInterceptor) (*anilist.AnimeAiringSchedule, error) {
	if err := c.record("AnimeAiringSchedule"); err != nil {
		return nil, err
	}
	ongoing := make([]*anilist.AnimeSchedule, 0)
	for _, id := range ids {
		ongoing = append(ongoing, &anilist.AnimeSchedule{ID: *id})
	}
	return &anilist.AnimeAiringSchedule{Ongoing: &anilist.AnimeAiringSchedule_Ongoing{Media: ongoing}}, nil
}

func (c *platClient) UpdateMediaListEntry(_ context.Context, mediaID *int, status *anilist.MediaListStatus, scoreRaw *int, progress *int, _ *anilist.FuzzyDateInput, _ *anilist.FuzzyDateInput, _ ...clientv2.RequestInterceptor) (*anilist.UpdateMediaListEntry, error) {
	if err := c.record("UpdateMediaListEntry"); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entryCalls = append(c.entryCalls, entryCall{MediaID: *mediaID, Status: status, ScoreRaw: scoreRaw, Progress: progress})
	return &anilist.UpdateMediaListEntry{}, nil
}

func (c *platClient) UpdateMediaListEntryProgress(_ context.Context, mediaID *int, progress *int, status *anilist.MediaListStatus, _ ...clientv2.RequestInterceptor) (*anilist.UpdateMediaListEntryProgress, error) {
	if err := c.record("UpdateMediaListEntryProgress"); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.progressCalls = append(c.progressCalls, progressCall{MediaID: *mediaID, Progress: *progress, Status: *status})
	return &anilist.UpdateMediaListEntryProgress{}, nil
}

func (c *platClient) UpdateMediaListEntryRepeat(_ context.Context, mediaID *int, repeat *int, _ ...clientv2.RequestInterceptor) (*anilist.UpdateMediaListEntryRepeat, error) {
	if err := c.record("UpdateMediaListEntryRepeat"); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.repeatCalls = append(c.repeatCalls, [2]int{*mediaID, *repeat})
	return &anilist.UpdateMediaListEntryRepeat{}, nil
}

func (c *platClient) DeleteEntry(_ context.Context, entryID *int, _ ...clientv2.RequestInterceptor) (*anilist.DeleteEntry, error) {
	if err := c.record("DeleteEntry"); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deleteCalls = append(c.deleteCalls, *entryID)
	return &anilist.DeleteEntry{}, nil
}

// fakeProvider is a custom source extension's provider, answering from maps.
type fakeProvider struct {
	identifier int
	anime      map[int]*anilist.BaseAnime
	manga      map[int]*anilist.BaseManga
	err        error
}

func (f *fakeProvider) GetExtensionIdentifier() int { return f.identifier }
func (f *fakeProvider) GetSettings() hibikecustomsource.Settings {
	return hibikecustomsource.Settings{SupportsAnime: true, SupportsManga: true}
}

func (f *fakeProvider) GetAnime(_ context.Context, ids []int) ([]*anilist.BaseAnime, error) {
	if f.err != nil {
		return nil, f.err
	}
	ret := make([]*anilist.BaseAnime, 0)
	for _, id := range ids {
		if m, ok := f.anime[id]; ok {
			cp := *m
			if m.Title != nil {
				title := *m.Title
				cp.Title = &title
			}
			ret = append(ret, &cp)
		}
	}
	return ret, nil
}

func (f *fakeProvider) ListAnime(context.Context, string, int, int) (*hibikecustomsource.ListAnimeResponse, error) {
	return nil, nil
}

func (f *fakeProvider) GetAnimeWithRelations(_ context.Context, id int) (*anilist.CompleteAnime, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &anilist.CompleteAnime{ID: id, Title: &anilist.CompleteAnime_Title{English: new("custom relations")}}, nil
}

func (f *fakeProvider) GetAnimeMetadata(context.Context, int) (*metadata.AnimeMetadata, error) {
	return nil, nil
}

func (f *fakeProvider) GetAnimeDetails(_ context.Context, _ int) (*anilist.AnimeDetailsById_Media, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &anilist.AnimeDetailsById_Media{SiteURL: new("https://example.org/custom")}, nil
}

func (f *fakeProvider) GetManga(_ context.Context, ids []int) ([]*anilist.BaseManga, error) {
	if f.err != nil {
		return nil, f.err
	}
	ret := make([]*anilist.BaseManga, 0)
	for _, id := range ids {
		if m, ok := f.manga[id]; ok {
			cp := *m
			ret = append(ret, &cp)
		}
	}
	return ret, nil
}

func (f *fakeProvider) ListManga(context.Context, string, int, int) (*hibikecustomsource.ListMangaResponse, error) {
	return nil, nil
}

func (f *fakeProvider) GetMangaDetails(_ context.Context, _ int) (*anilist.MangaDetailsById_Media, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &anilist.MangaDetailsById_Media{SiteURL: new("https://example.org/custom-manga")}, nil
}

const (
	fakeExtID         = "fake-source"
	fakeExtIdentifier = 3
)

type testPlatform struct {
	*AnilistPlatform
	client   *platClient
	provider *fakeProvider
	hooks    hook.Manager
}

// newTestPlatform builds the platform as the app does (NewAnilistPlatform, so the client is
// wrapped in a cache layer, behind the catalog module's two-level cache as core.NewApp sets
// it up), with one custom source extension. Unless keepCacheLayer is set, the cache layer is
// closed and the platform talks to the fake directly, so these tests lock the platform's own
// behaviour (the caches have their own tests in internal/catalog/anilistcache and
// internal/modules/catalog/infrastructure/catalogcache).
func newTestPlatform(t *testing.T, keepCacheLayer bool) *testPlatform {
	t.Helper()
	prevHooks := hook.GlobalHookManager
	hm := hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()})
	hook.SetGlobalHookManager(hm)
	t.Cleanup(func() { hook.SetGlobalHookManager(prevHooks) })

	env := testutil.NewTestEnv(t)
	provider := &fakeProvider{
		identifier: fakeExtIdentifier,
		anime:      map[int]*anilist.BaseAnime{7: {ID: 7, Title: &anilist.BaseAnime_Title{English: new("Custom Anime")}}},
		manga:      map[int]*anilist.BaseManga{8: {ID: 8, Title: &anilist.BaseManga_Title{English: new("Custom Manga")}}},
	}
	var bank extension.UnifiedBank = extbank.NewStandalone()
	ext := extension.NewCustomSourceExtension(&extension.Extension{
		ID: fakeExtID, Name: fakeExtID, Version: "1.0.0", ManifestURI: "builtin",
		Language: extension.LanguageGo, Type: extension.TypeCustomSource,
	}, provider)
	ext.SetExtensionIdentifier(fakeExtIdentifier)
	bank.Set(fakeExtID, ext)

	client := newPlatClient(t)
	client.animeCollection = &anilist.AnimeCollection{MediaListCollection: &anilist.AnimeCollection_MediaListCollection{}}
	client.mangaCollection = &anilist.MangaCollection{MediaListCollection: &anilist.MangaCollection_MediaListCollection{}}

	logger := zerolog.Nop()
	catalogCache, err := catalogcache.Open(t.TempDir(), logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = catalogCache.Close() })
	health := anilistcache.NewHealth()
	health.UseCatalogCache(catalogCache)
	p := NewAnilistPlatform(health, util.NewRef[anilist.AnilistClient](client), util.NewRef(bank), &logger, env.NewDatabase("")).(*AnilistPlatform)
	t.Cleanup(p.Close)
	if !keepCacheLayer {
		anilistcache.CloseCacheLayer(p.anilistClient)
		p.anilistClient = client
	}
	return &testPlatform{AnilistPlatform: p, client: client, provider: provider, hooks: hm}
}

func customID(localID int) int {
	return customsource.GenerateMediaId(fakeExtIdentifier, localID)
}

func animeList(status *anilist.MediaListStatus, entries ...*anilist.AnimeCollection_MediaListCollection_Lists_Entries) *anilist.AnimeCollection_MediaListCollection_Lists {
	return &anilist.AnimeCollection_MediaListCollection_Lists{Status: status, Entries: entries}
}

func animeEntry(mediaID int) *anilist.AnimeCollection_MediaListCollection_Lists_Entries {
	return &anilist.AnimeCollection_MediaListCollection_Lists_Entries{ID: 100 + mediaID, Media: &anilist.BaseAnime{ID: mediaID}}
}

func customIDFor(identifier, localID int) int {
	return customsource.GenerateMediaId(identifier, localID)
}
