package cron

import (
	"context"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeApp records what the jobs call.
type fakeApp struct {
	offline, simulated, noLibrary atomic.Bool
	panicOnRefresh                atomic.Bool

	animeRefreshes, mangaRefreshes, releaseRefetches, announcementFetches atomic.Int32

	mu     sync.Mutex
	events []string
}

func (f *fakeApp) IsOffline() bool          { return f.offline.Load() }
func (f *fakeApp) IsSimulatedUser() bool    { return f.simulated.Load() }
func (f *fakeApp) HasLibrarySettings() bool { return !f.noLibrary.Load() }
func (f *fakeApp) RefreshAnimeCollection() (*anilist.AnimeCollection, error) {
	f.animeRefreshes.Add(1)
	if f.panicOnRefresh.Load() {
		panic("refresh failed")
	}
	return &anilist.AnimeCollection{}, nil
}
func (f *fakeApp) RefreshMangaCollection() (*anilist.MangaCollection, error) {
	f.mangaRefreshes.Add(1)
	return &anilist.MangaCollection{}, nil
}
func (f *fakeApp) SendEvent(t string, _ interface{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, t)
}
func (f *fakeApp) RefetchReleases()    { f.releaseRefetches.Add(1) }
func (f *fakeApp) FetchAnnouncements() { f.announcementFetches.Add(1) }

func (f *fakeApp) sentEvents() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.events...)
}

const (
	fast  = 2 * time.Millisecond
	never = time.Hour
)

// run starts the jobs with the given intervals until the test ends.
func run(t *testing.T, app App, every intervals) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	runJobs(ctx, app, every)
}

func eventually(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	require.Eventually(t, cond, 5*time.Second, time.Millisecond, msg)
}

// The intervals the server uses.
func TestDefaultIntervals(t *testing.T) {
	assert.Equal(t, intervals{
		refreshAnilist:          10 * time.Minute,
		refreshAnilistSimulated: 30 * time.Minute,
		refetchRelease:          time.Hour,
		refetchAnnouncements:    10 * time.Minute,
	}, defaultIntervals())
}

// Online with a real AniList account: the AniList refresh (anime, then manga, each followed by its
// event), the release check and the announcements run; the simulated user's refresh doesn't.
func TestJobsRunOnlineForARealAccount(t *testing.T) {
	app := &fakeApp{}
	run(t, app, intervals{refreshAnilist: fast, refreshAnilistSimulated: never, refetchRelease: fast, refetchAnnouncements: fast})

	eventually(t, func() bool {
		return app.mangaRefreshes.Load() >= 2 && app.releaseRefetches.Load() >= 2 && app.announcementFetches.Load() >= 2
	}, "every job ran")
	evs := app.sentEvents()
	require.GreaterOrEqual(t, len(evs), 2)
	assert.Equal(t, []string{events.RefreshedAnilistAnimeCollection, events.RefreshedAnilistMangaCollection}, evs[:2])
}

// The real account's refresh skips a simulated user, and the simulated user's refresh skips a
// real account.
func TestAnilistRefreshFollowsTheKindOfUser(t *testing.T) {
	t.Run("simulated user, real account's ticker", func(t *testing.T) {
		app := &fakeApp{}
		app.simulated.Store(true)
		run(t, app, intervals{refreshAnilist: fast, refreshAnilistSimulated: never, refetchRelease: never, refetchAnnouncements: fast})
		eventually(t, func() bool { return app.announcementFetches.Load() >= 5 }, "the jobs ticked")
		assert.Zero(t, app.animeRefreshes.Load())
	})
	t.Run("simulated user, simulated ticker", func(t *testing.T) {
		app := &fakeApp{}
		app.simulated.Store(true)
		run(t, app, intervals{refreshAnilist: never, refreshAnilistSimulated: fast, refetchRelease: never, refetchAnnouncements: never})
		eventually(t, func() bool { return app.mangaRefreshes.Load() >= 2 }, "the simulated user's refresh ran")
	})
	t.Run("real account, simulated ticker", func(t *testing.T) {
		app := &fakeApp{}
		run(t, app, intervals{refreshAnilist: never, refreshAnilistSimulated: fast, refetchRelease: never, refetchAnnouncements: fast})
		eventually(t, func() bool { return app.announcementFetches.Load() >= 5 }, "the jobs ticked")
		assert.Zero(t, app.animeRefreshes.Load())
	})
}

// Offline, no job does anything.
func TestNoJobRunsOffline(t *testing.T) {
	app := &fakeApp{}
	app.offline.Store(true)
	run(t, app, intervals{refreshAnilist: fast, refreshAnilistSimulated: fast, refetchRelease: fast, refetchAnnouncements: fast})
	time.Sleep(50 * time.Millisecond)
	assert.Zero(t, app.animeRefreshes.Load())
	assert.Zero(t, app.releaseRefetches.Load())
	assert.Zero(t, app.announcementFetches.Load())
	assert.Empty(t, app.sentEvents())
}

// Without library settings the AniList refresh does nothing.
func TestAnilistRefreshNeedsTheLibrarySettings(t *testing.T) {
	app := &fakeApp{}
	app.noLibrary.Store(true)
	RefreshAnilistDataJob(&JobCtx{App: app})
	assert.Zero(t, app.animeRefreshes.Load())
	assert.Empty(t, app.sentEvents())
}

// A panic in the AniList refresh is recovered: the job keeps running at the next tick.
func TestAnilistRefreshRecoversFromAPanic(t *testing.T) {
	app := &fakeApp{}
	app.panicOnRefresh.Store(true)
	run(t, app, intervals{refreshAnilist: fast, refreshAnilistSimulated: never, refetchRelease: never, refetchAnnouncements: never})
	eventually(t, func() bool { return app.animeRefreshes.Load() >= 3 }, "the refresh ran again after panicking")
	assert.Zero(t, app.mangaRefreshes.Load(), "nothing after the panic runs")
	assert.Empty(t, app.sentEvents())
}
