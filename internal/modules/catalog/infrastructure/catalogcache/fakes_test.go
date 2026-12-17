package catalogcache

import (
	"context"
	"errors"
	"seanime/internal/modules/catalog/contracts/anilist"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// Nothing here talks to AniList: fakeAniList stands in for it, without a token.

var errFakeDown = errors.New("fake AniList down")

// fakeAniList answers the catalog reads with made-up media and counts the calls. Methods it
// doesn't implement panic (the embedded nil interface): the tests must not reach them.
type fakeAniList struct {
	anilist.AnilistClient

	mu      sync.Mutex
	calls   map[string]int
	users   []string
	fail    error
	title   string
	airing  int           // nextAiringEpisode.airingAt of the anime (0: none)
	block   chan struct{} // when set, every catalog read waits for it to close
	authed  bool
	started chan struct{} // receives once per catalog read that started (when set)
	hang    bool          // every catalog read waits until its context ends (a hung AniList)
	delay   time.Duration // every catalog read first waits this long, honouring its context (a 429's Retry-After)
}

func newFakeAniList() *fakeAniList {
	return &fakeAniList{calls: map[string]int{}, title: "v1"}
}

func (f *fakeAniList) count(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[method]
}

func (f *fakeAniList) set(fn func(f *fakeAniList)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

// read records a catalog read, waits if blocked, and returns the current failure and title.
func (f *fakeAniList) read(ctx context.Context, method string) (error, string, int) {
	f.mu.Lock()
	f.calls[method]++
	block, started, hang, delay := f.block, f.started, f.hang, f.delay
	f.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err(), "", 0
		}
	}
	if started != nil {
		started <- struct{}{}
	}
	if block != nil {
		<-block
	}
	if hang {
		<-ctx.Done()
		return ctx.Err(), "", 0
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fail, f.title, f.airing
}

func (f *fakeAniList) IsAuthenticated() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.authed
}

func (f *fakeAniList) BaseAnimeByID(ctx context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.BaseAnimeByID, error) {
	err, title, airing := f.read(ctx, "BaseAnimeByID")
	if err != nil {
		return nil, err
	}
	m := &anilist.BaseAnime{ID: *id, Title: &anilist.BaseAnime_Title{English: new(title)}}
	if airing > 0 {
		m.NextAiringEpisode = &anilist.BaseAnime_NextAiringEpisode{AiringAt: airing, Episode: 5, TimeUntilAiring: 999999}
	}
	return &anilist.BaseAnimeByID{Media: m}, nil
}

func (f *fakeAniList) AnimeDetailsByID(ctx context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.AnimeDetailsByID, error) {
	err, _, _ := f.read(ctx, "AnimeDetailsByID")
	if err != nil {
		return nil, err
	}
	return &anilist.AnimeDetailsByID{Media: &anilist.AnimeDetailsById_Media{ID: *id}}, nil
}

func (f *fakeAniList) AnimeAiringScheduleRaw(ctx context.Context, ids []*int, _ ...clientv2.RequestInterceptor) (*anilist.AnimeAiringScheduleRaw, error) {
	err, _, _ := f.read(ctx, "AnimeAiringScheduleRaw")
	if err != nil {
		return nil, err
	}
	return &anilist.AnimeAiringScheduleRaw{}, nil
}

func (f *fakeAniList) ListAnime(ctx context.Context, page *int, search *string, _ *int, _ []*anilist.MediaSort, _ []*anilist.MediaStatus, _ []*string, _ []*string, _ *int, _ *anilist.MediaSeason, _ *int, _ *anilist.MediaFormat, _ *bool, _ ...clientv2.RequestInterceptor) (*anilist.ListAnime, error) {
	err, title, _ := f.read(ctx, "ListAnime")
	if err != nil {
		return nil, err
	}
	return &anilist.ListAnime{Page: &anilist.ListAnime_Page{Media: []*anilist.BaseAnime{{ID: *page, Title: &anilist.BaseAnime_Title{English: new(title + "-" + *search)}}}}}, nil
}

func (f *fakeAniList) SearchBaseAnimeByIds(ctx context.Context, ids []*int, _ *int, _ *int, _ []*anilist.MediaStatus, _ *bool, _ []*anilist.MediaSort, _ *anilist.MediaSeason, _ *int, _ *string, _ *anilist.MediaFormat, _ ...clientv2.RequestInterceptor) (*anilist.SearchBaseAnimeByIds, error) {
	err, _, _ := f.read(ctx, "SearchBaseAnimeByIds")
	if err != nil {
		return nil, err
	}
	return &anilist.SearchBaseAnimeByIds{Page: &anilist.SearchBaseAnimeByIds_Page{}}, nil
}

// The per-user reads and list changes, as the per-user cache layer would answer them.

func (f *fakeAniList) AnimeCollection(ctx context.Context, userName *string, _ ...clientv2.RequestInterceptor) (*anilist.AnimeCollection, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls["AnimeCollection"]++
	name := "<nil>"
	if userName != nil {
		name = *userName
	}
	f.users = append(f.users, name)
	return &anilist.AnimeCollection{MediaListCollection: &anilist.AnimeCollection_MediaListCollection{
		Lists: []*anilist.AnimeCollection_MediaListCollection_Lists{{Name: new(name)}},
	}}, nil
}

func (f *fakeAniList) GetViewer(ctx context.Context, _ ...clientv2.RequestInterceptor) (*anilist.GetViewer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls["GetViewer"]++
	return &anilist.GetViewer{}, nil
}

func (f *fakeAniList) UpdateMediaListEntryProgress(ctx context.Context, mediaID *int, _ *int, _ *anilist.MediaListStatus, _ ...clientv2.RequestInterceptor) (*anilist.UpdateMediaListEntryProgress, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls["UpdateMediaListEntryProgress"]++
	return &anilist.UpdateMediaListEntryProgress{SaveMediaListEntry: &anilist.UpdateMediaListEntryProgress_SaveMediaListEntry{ID: *mediaID}}, nil
}

func (f *fakeAniList) CustomQuery(_ []byte, _ *zerolog.Logger, _ ...string) (interface{}, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls["CustomQuery"]++
	return "raw", nil
}

// clock is a settable time.Now.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock() *clock { return &clock{now: time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// harness is a cache with one wrapped client in front of a fake AniList.
type harness struct {
	cache    *Cache
	client   *Client
	upstream *fakeAniList // asked on a miss (CatalogUpstream.Client)
	perUser  *fakeAniList // the per-user layer (CatalogUpstream.PerUser)
	clock    *clock
	working  atomic.Bool
	enabled  atomic.Bool
	reportMu sync.Mutex
	reports  []error
}

func newHarness(t *testing.T, dataDir string, opts ...Option) *harness {
	t.Helper()
	h := &harness{upstream: newFakeAniList(), perUser: newFakeAniList(), clock: newClock()}
	h.working.Store(true)
	h.enabled.Store(true)
	cache, err := Open(dataDir, zerolog.Nop(), append([]Option{WithClock(h.clock.Now)}, opts...)...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cache.Close() })
	h.cache = cache
	h.client = h.wrap(h.upstream)
	return h
}

// wrap returns another client of the same cache, in front of upstream.
func (h *harness) wrap(upstream *fakeAniList) *Client {
	return h.cache.Wrap(anilist.CatalogUpstream{
		PerUser:   h.perUser,
		Client:    func() anilist.AnilistClient { return upstream },
		Report:    h.report,
		IsWorking: h.working.Load,
		Enabled:   h.enabled.Load,
	}).(*Client)
}

func (h *harness) report(err error) {
	h.reportMu.Lock()
	defer h.reportMu.Unlock()
	h.reports = append(h.reports, err)
}

func (h *harness) reported() []error {
	h.reportMu.Lock()
	defer h.reportMu.Unlock()
	return append([]error(nil), h.reports...)
}

func (h *harness) anime(t *testing.T, id int) *anilist.BaseAnime {
	t.Helper()
	res, err := h.client.BaseAnimeByID(context.Background(), new(id))
	require.NoError(t, err)
	return res.Media
}

func eventually(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	require.Eventually(t, cond, 5*time.Second, 5*time.Millisecond, msg)
}
