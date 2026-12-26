package preparenext

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	debrid "seanime/internal/modules/debrid/contracts"
	library "seanime/internal/modules/library/contracts"
	playback "seanime/internal/modules/playback/contracts"
	profiles "seanime/internal/modules/profiles/contracts"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type pickCall struct {
	profileID int64
	mediaID   int
	episode   int
}

type fakeFinder struct {
	mu    sync.Mutex
	calls []pickCall
	pick  Pick
	err   error
}

func (f *fakeFinder) PickRelease(ctx context.Context, mediaID, episode int) (Pick, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, pickCall{profiles.IDFromContext(ctx), mediaID, episode})
	return f.pick, f.err
}

func (f *fakeFinder) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type fakeAdder struct {
	mu    sync.Mutex
	added []Pick
	err   error
}

func (a *fakeAdder) AddRelease(_ context.Context, p Pick) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.added = append(a.added, p)
	return a.err
}

func (a *fakeAdder) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.added)
}

type fakeCatalog struct {
	total, airing int
	err           error
}

func (c fakeCatalog) NextEpisode(context.Context, int, int) (int, int, error) {
	return c.total, c.airing, c.err
}

type fakeSettings struct {
	mu       sync.Mutex
	key      string
	disabled map[int64]bool
}

func (s *fakeSettings) Enabled(_ context.Context, pid int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.disabled[pid]
}

func (s *fakeSettings) Key(ctx context.Context) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if profiles.IDFromContext(ctx) <= 0 {
		return "no profile"
	}
	return s.key
}

func (s *fakeSettings) setKey(k string) {
	s.mu.Lock()
	s.key = k
	s.mu.Unlock()
}

type harness struct {
	svc      *Service
	clock    *fakeClock
	finder   *fakeFinder
	adder    *fakeAdder
	settings *fakeSettings
	mu       sync.Mutex
	events   []playback.NextEpisodeEvent
}

func (h *harness) published() []playback.NextEpisodeEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]playback.NextEpisodeEvent(nil), h.events...)
}

func newHarness(t *testing.T, cached bool, catalog Catalog) *harness {
	t.Helper()
	h := &harness{
		clock: &fakeClock{now: time.Unix(1_800_000_000, 0)},
		finder: &fakeFinder{pick: Pick{Found: true, Cached: cached, ProviderID: "torbox", InfoHash: "abc",
			FileID: "3", FilePath: "/Show/Show - 04.mkv", Release: "release-4"}},
		adder:    &fakeAdder{},
		settings: &fakeSettings{key: "k1", disabled: map[int64]bool{}},
	}
	if catalog == nil {
		catalog = fakeCatalog{total: 12}
	}
	h.svc = New(Deps{Finder: h.finder, Adder: h.adder, Catalog: catalog, Settings: h.settings, Clock: h.clock,
		Publish: func(ev playback.NextEpisodeEvent) {
			h.mu.Lock()
			h.events = append(h.events, ev)
			h.mu.Unlock()
		}})
	t.Cleanup(h.svc.Close)
	return h
}

// progress sends a progress update of profile pid in mediaID's episode at pos of 1400 s and waits
// for the work it started.
func (h *harness) progress(pid int64, mediaID, episode int, pos float64) {
	h.svc.OnProgress(library.EpisodeProgressEvent{ProfileID: pid, MediaID: mediaID, Episode: episode, Position: pos, Duration: 1400})
	h.svc.wait()
}

func profileCtx(pid int64) context.Context {
	return profiles.WithProfile(context.Background(), &profiles.Profile{ID: pid})
}

func TestHalfTriggersOneSearchOnly(t *testing.T) {
	h := newHarness(t, false, nil)
	h.progress(1, 7, 3, 300)
	assert.Equal(t, 0, h.finder.count(), "before half")
	for _, pos := range []float64{700, 715, 800, 900, 1000} {
		h.progress(1, 7, 3, pos)
	}
	require.Equal(t, 1, h.finder.count(), "one search per episode")
	assert.Equal(t, pickCall{1, 7, 4}, h.finder.calls[0], "the next episode, for the profile")
	assert.Equal(t, 0, h.adder.count(), "at half nothing is added to the debrid service")
	assert.Empty(t, h.published(), "nor prepared by others (the translation reads the file through the debrid service)")
	h.progress(1, 7, 3, 1190)
	events := h.published()
	require.Len(t, events, 1)
	assert.Equal(t, playback.NextEpisodeEvent{ProfileID: 1, MediaID: 7, Episode: 4, Provider: "torbox", InfoHash: "abc",
		FileID: "3", FilePath: "/Show/Show - 04.mkv"}, events[0], "after the add at 85 %")
}

func TestUncachedIsAddedAt85Percent(t *testing.T) {
	h := newHarness(t, false, nil)
	h.progress(1, 7, 3, 700)
	assert.Equal(t, 0, h.adder.count())
	h.progress(1, 7, 3, 1100)
	assert.Equal(t, 0, h.adder.count(), "under 85 %")
	h.progress(1, 7, 3, 1190)
	require.Equal(t, 1, h.adder.count())
	assert.Equal(t, "release-4", h.adder.added[0].Release)
	h.progress(1, 7, 3, 1300)
	assert.Equal(t, 1, h.adder.count(), "added once")
	assert.Equal(t, 1, h.finder.count())
}

// The owner's decision (TorBox Essential: 3 slots, 60 uncached an hour, 300 requests a minute;
// whether a cached add takes a slot isn't documented): a cached release waits for 85 % too.
func TestCachedIsAlsoAddedOnlyAt85Percent(t *testing.T) {
	h := newHarness(t, true, nil)
	h.progress(1, 7, 3, 700)
	assert.Equal(t, 0, h.adder.count(), "nothing at half, cached or not")
	h.progress(1, 7, 3, 1190)
	require.Equal(t, 1, h.adder.count())
	h.progress(1, 7, 3, 1300)
	assert.Equal(t, 1, h.adder.count(), "added once")
	events := h.published()
	require.Len(t, events, 1)
	assert.True(t, events[0].Cached, "the translation prepares a cached file")
}

// A refusal for lack of room in the debrid account skips the preparation silently: no event, no
// second try, and Next searches as usual.
func TestNoRoomInTheDebridAccountSkipsSilently(t *testing.T) {
	for name, err := range map[string]error{
		"slot limit":    errors.New("torbox: request failed: ACTIVE_LIMIT: you have too many active torrents"),
		"rate limited":  fmt.Errorf("request failed: code 429: %w", debrid.ErrRateLimited),
		"rate exceeded": errors.New("RATE_LIMIT_EXCEEDED"),
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, true, nil)
			h.adder.mu.Lock()
			h.adder.err = err
			h.adder.mu.Unlock()
			h.progress(1, 7, 3, 700)
			h.progress(1, 7, 3, 1190)
			require.Equal(t, 1, h.adder.count())
			h.progress(1, 7, 3, 1250)
			h.progress(1, 7, 3, 1350)
			assert.Equal(t, 1, h.adder.count(), "not tried again")
			assert.Equal(t, 1, h.finder.count(), "not searched again")
			assert.Empty(t, h.published(), "nothing prepared ahead")
			_, ok := h.svc.Take(profileCtx(1), 7, 4)
			assert.False(t, ok, "Next takes the normal flow")
		})
	}
	assert.False(t, IsCapacityError(errors.New("torbox: file not found in torrent")))
	assert.False(t, IsCapacityError(nil))
}

// Another failure keeps the choice: the start adds it again.
func TestOtherAddFailureKeepsTheChoice(t *testing.T) {
	h := newHarness(t, false, nil)
	h.adder.mu.Lock()
	h.adder.err = errors.New("network down")
	h.adder.mu.Unlock()
	h.progress(1, 7, 3, 700)
	h.progress(1, 7, 3, 1190)
	_, ok := h.svc.Take(profileCtx(1), 7, 4)
	assert.True(t, ok)
}

func TestSeekPastTheEndSearchesAndAddsAtOnce(t *testing.T) {
	h := newHarness(t, false, nil)
	h.progress(1, 7, 3, 1250)
	assert.Equal(t, 1, h.finder.count())
	assert.Equal(t, 1, h.adder.count())
}

func TestNextUsesTheStoredChoice(t *testing.T) {
	h := newHarness(t, false, nil)
	h.progress(1, 7, 3, 700)
	pick, ok := h.svc.Take(profileCtx(1), 7, 4)
	require.True(t, ok)
	assert.Equal(t, "release-4", pick.Release)
	_, ok = h.svc.Take(profileCtx(1), 7, 4)
	assert.False(t, ok, "used once")
	// A late progress update of episode 3 doesn't search again.
	h.progress(1, 7, 3, 1350)
	assert.Equal(t, 1, h.finder.count(), "no second search")
}

func TestTakeOnlyForItsProfileAndEpisode(t *testing.T) {
	h := newHarness(t, false, nil)
	h.progress(1, 7, 3, 700)
	_, ok := h.svc.Take(profileCtx(2), 7, 4)
	assert.False(t, ok, "another profile")
	_, ok = h.svc.Take(context.Background(), 7, 4)
	assert.False(t, ok, "no profile")
	_, ok = h.svc.Take(profileCtx(1), 7, 5)
	assert.False(t, ok, "another episode")
	_, ok = h.svc.Take(profileCtx(1), 8, 4)
	assert.False(t, ok, "another anime")
	_, ok = h.svc.Take(profileCtx(1), 7, 4)
	assert.True(t, ok)
}

func TestDiscardRules(t *testing.T) {
	t.Run("another anime", func(t *testing.T) {
		h := newHarness(t, false, nil)
		h.progress(1, 7, 3, 700)
		h.progress(1, 9, 1, 100)
		_, ok := h.svc.Take(profileCtx(1), 7, 4)
		assert.False(t, ok)
	})
	t.Run("settings changed", func(t *testing.T) {
		h := newHarness(t, false, nil)
		h.progress(1, 7, 3, 700)
		h.settings.setKey("k2")
		_, ok := h.svc.Take(profileCtx(1), 7, 4)
		assert.False(t, ok, "chosen with other language settings")
		h.progress(1, 7, 3, 800)
		assert.Equal(t, 2, h.finder.count(), "searched again with the new settings")
		_, ok = h.svc.Take(profileCtx(1), 7, 4)
		assert.True(t, ok)
	})
	t.Run("an hour later", func(t *testing.T) {
		h := newHarness(t, false, nil)
		h.progress(1, 7, 3, 700)
		h.clock.advance(time.Hour)
		_, ok := h.svc.Take(profileCtx(1), 7, 4)
		assert.False(t, ok)
		h.progress(1, 7, 3, 800)
		assert.Equal(t, 2, h.finder.count(), "a fresh search")
	})
	t.Run("profiles are separate", func(t *testing.T) {
		h := newHarness(t, false, nil)
		h.progress(1, 7, 3, 700)
		h.progress(2, 9, 1, 700)
		assert.Equal(t, 2, h.finder.count())
		_, ok := h.svc.Take(profileCtx(1), 7, 4)
		assert.True(t, ok, "profile 2's anime doesn't discard profile 1's choice")
		_, ok = h.svc.Take(profileCtx(2), 9, 2)
		assert.True(t, ok)
	})
	t.Run("profile switched it off", func(t *testing.T) {
		h := newHarness(t, false, nil)
		h.progress(1, 7, 3, 700)
		h.settings.mu.Lock()
		h.settings.disabled[1] = true
		h.settings.mu.Unlock()
		h.progress(1, 7, 3, 800)
		_, ok := h.svc.Take(profileCtx(1), 7, 4)
		assert.False(t, ok)
		h.progress(1, 7, 4, 800)
		assert.Equal(t, 1, h.finder.count(), "nothing while off")
	})
}

func TestNotAiredPublishesForTheAiringQueue(t *testing.T) {
	h := newHarness(t, false, fakeCatalog{total: 0, airing: 4})
	h.progress(1, 7, 3, 700)
	h.progress(1, 7, 3, 1300)
	assert.Equal(t, 0, h.finder.count(), "nothing to search")
	assert.Equal(t, 0, h.adder.count())
	events := h.published()
	require.Len(t, events, 1, "once")
	assert.Equal(t, playback.NextEpisodeEvent{ProfileID: 1, MediaID: 7, Episode: 4, NotAired: true}, events[0])
}

func TestFinaleDoesNothing(t *testing.T) {
	h := newHarness(t, false, fakeCatalog{total: 12})
	h.progress(1, 7, 12, 700)
	assert.Equal(t, 0, h.finder.count())
	assert.Empty(t, h.published())
}

func TestFailuresAreSilent(t *testing.T) {
	t.Run("search fails", func(t *testing.T) {
		h := newHarness(t, false, nil)
		h.finder.err = errors.New("no torrents found")
		h.progress(1, 7, 3, 700)
		h.progress(1, 7, 3, 1300)
		assert.Equal(t, 1, h.finder.count(), "not retried every update")
		assert.Equal(t, 0, h.adder.count())
		assert.Empty(t, h.published())
		_, ok := h.svc.Take(profileCtx(1), 7, 4)
		assert.False(t, ok, "the start searches as usual")
	})
	t.Run("nothing found", func(t *testing.T) {
		h := newHarness(t, false, nil)
		h.finder.pick = Pick{}
		h.progress(1, 7, 3, 700)
		_, ok := h.svc.Take(profileCtx(1), 7, 4)
		assert.False(t, ok)
		assert.Empty(t, h.published())
	})
	t.Run("catalog fails", func(t *testing.T) {
		h := newHarness(t, false, fakeCatalog{err: errors.New("anilist down")})
		h.progress(1, 7, 3, 700)
		assert.Equal(t, 0, h.finder.count())
		assert.Empty(t, h.published())
	})
	t.Run("add fails", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.adder.err = errors.New("service down")
		h.progress(1, 7, 3, 700)
		h.progress(1, 7, 3, 1300)
		assert.Equal(t, 1, h.adder.count(), "not retried")
		_, ok := h.svc.Take(profileCtx(1), 7, 4)
		assert.True(t, ok, "the choice is still used: the start adds it itself")
	})
}

func TestDisabledByEnvironment(t *testing.T) {
	finder := &fakeFinder{pick: Pick{Found: true}}
	svc := New(Deps{Finder: finder, Disabled: true})
	defer svc.Close()
	svc.OnProgress(library.EpisodeProgressEvent{ProfileID: 1, MediaID: 7, Episode: 3, Position: 900, Duration: 1000})
	svc.wait()
	assert.Equal(t, 0, finder.count())
}

func TestNoProfileIsIgnored(t *testing.T) {
	h := newHarness(t, false, nil)
	h.progress(0, 7, 3, 900)
	assert.Equal(t, 0, h.finder.count())
}

// One search at a time per profile: updates while it runs start nothing.
func TestOneSearchAtATimePerProfile(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 4)
	finder := &blockingFinder{release: release, started: started}
	svc := New(Deps{Finder: finder, Clock: &fakeClock{now: time.Unix(1_800_000_000, 0)}})
	defer svc.Close()
	ev := library.EpisodeProgressEvent{ProfileID: 1, MediaID: 7, Episode: 3, Position: 800, Duration: 1400}
	svc.OnProgress(ev)
	<-started
	ev.Position = 900
	svc.OnProgress(ev)
	ev.Position = 1300
	svc.OnProgress(ev)
	close(release)
	svc.wait()
	assert.Equal(t, int32(1), finder.calls())
}

type blockingFinder struct {
	mu      sync.Mutex
	n       int32
	release chan struct{}
	started chan struct{}
}

func (f *blockingFinder) PickRelease(ctx context.Context, _, _ int) (Pick, error) {
	f.mu.Lock()
	f.n++
	f.mu.Unlock()
	f.started <- struct{}{}
	select {
	case <-f.release:
	case <-ctx.Done():
	}
	return Pick{Found: true}, nil
}

func (f *blockingFinder) calls() int32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.n
}
