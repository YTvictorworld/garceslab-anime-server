package application_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/domain"
)

type fakeCatalog struct {
	mu   sync.Mutex
	info application.SeriesInfo
}

func (c *fakeCatalog) Series(context.Context, int) (application.SeriesInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.info, nil
}

type fakeFinder struct {
	mu   sync.Mutex
	pick application.ReleasePick
	n    int
}

func (f *fakeFinder) Pick(context.Context, int64, int, int) (application.ReleasePick, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	return f.pick, nil
}

func (h *harness) restartWith(cat application.Catalog, finder application.ReleaseFinder) {
	h.stop()
	h.svc = application.New(application.Deps{Store: h.store, Files: h.files, Extractor: h.ext, NewLLM: func(string, string) application.LLM { return h.llm },
		Prefs: h.prefs, Events: h.ev, Clock: h.clock, Log: zerolog.Nop(), Catalog: cat, Finder: finder})
	require.NoError(h.t, h.svc.Start(context.Background()))
	require.Eventually(h.t, func() bool { return h.svc.Info(context.Background()).Online }, 5*time.Second, 5*time.Millisecond)
}

func TestAiringQueue(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	airs := h.clock.Now().Add(20 * time.Hour)
	cat := &fakeCatalog{info: application.SeriesInfo{Title: "X", Releasing: true, NextEpisode: 11, NextAiringAt: airs}}
	finder := &fakeFinder{}
	h.restartWith(cat, finder)

	_, ok, err := h.svc.WatchAiring(ctx, 1, 100, 9)
	require.NoError(t, err)
	require.False(t, ok, "only when watching the last aired episode")
	e, ok, err := h.svc.WatchAiring(ctx, 1, 100, 10)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, airs.Add(30*time.Minute), e.NextCheckAt)
	_, ok, _ = h.svc.WatchAiring(ctx, 1, 100, 10)
	require.False(t, ok, "one entry per profile, anime and episode")

	// Not aired yet: nothing happens.
	require.NoError(t, h.svc.CheckAiring(ctx))
	require.Equal(t, 0, finder.n)

	// The airing moved later; at the old time it is rescheduled.
	cat.mu.Lock()
	cat.info.NextAiringAt = airs.Add(2 * time.Hour)
	cat.mu.Unlock()
	h.clock.Add(21 * time.Hour)
	require.NoError(t, h.svc.CheckAiring(ctx))
	got, _ := h.store.GetAiring(ctx, e.ID)
	require.Equal(t, domain.AiringWaiting, got.Status)
	require.Equal(t, airs.Add(2*time.Hour+30*time.Minute), got.NextCheckAt)

	// Aired, no release yet → retry in an hour.
	h.clock.Add(2 * time.Hour)
	require.NoError(t, h.svc.CheckAiring(ctx))
	got, _ = h.store.GetAiring(ctx, e.ID)
	require.Equal(t, "no releases yet", got.LastReason)
	require.Equal(t, h.clock.Now().Add(time.Hour), got.NextCheckAt)

	// Only uncached.
	finder.mu.Lock()
	finder.pick = application.ReleasePick{Found: true}
	finder.mu.Unlock()
	h.clock.Add(time.Hour)
	require.NoError(t, h.svc.CheckAiring(ctx))
	got, _ = h.store.GetAiring(ctx, e.ID)
	require.Equal(t, "only releases that are not cached", got.LastReason)

	// Cached, no Spanish → a job for that file, then done.
	f := file(50)
	h.ext.add(f, english(), 15)
	finder.mu.Lock()
	finder.pick = application.ReleasePick{Found: true, Cached: true, File: f}
	finder.mu.Unlock()
	h.clock.Add(time.Hour)
	require.NoError(t, h.svc.CheckAiring(ctx))
	got, _ = h.store.GetAiring(ctx, e.ID)
	require.Equal(t, domain.AiringQueued, got.Status)
	require.NotEmpty(t, got.JobID)
	h.waitDone(got.JobID)
	h.clock.Add(time.Hour)
	require.NoError(t, h.svc.CheckAiring(ctx))
	got, _ = h.store.GetAiring(ctx, e.ID)
	require.Equal(t, domain.AiringDone, got.Status)
}

func TestAiringHasSpanishExpiryAndCancel(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	airs := h.clock.Now().Add(time.Hour)
	cat := &fakeCatalog{info: application.SeriesInfo{Releasing: true, NextEpisode: 3, NextAiringAt: airs}}
	f := file(60)
	h.ext.add(f, append(english(), domain.Track{Number: 5, Codec: domain.CodecSRT, Languages: []string{"es"}}), 5)
	finder := &fakeFinder{pick: application.ReleasePick{Found: true, Cached: true, File: f}}
	h.restartWith(cat, finder)
	e, ok, err := h.svc.WatchAiring(ctx, 1, 100, 2)
	require.NoError(t, err)
	require.True(t, ok)
	h.clock.Add(2 * time.Hour)
	require.NoError(t, h.svc.CheckAiring(ctx))
	got, _ := h.store.GetAiring(ctx, e.ID)
	require.Equal(t, domain.AiringHasSpanish, got.Status, "a release with Spanish wins: nothing is translated")

	cat.mu.Lock()
	cat.info.NextEpisode = 4
	cat.mu.Unlock()
	e2, ok, _ := h.svc.WatchAiring(ctx, 1, 100, 3)
	require.True(t, ok)
	finder.mu.Lock()
	finder.pick = application.ReleasePick{}
	finder.mu.Unlock()
	h.clock.Add(8 * 24 * time.Hour)
	require.NoError(t, h.svc.CheckAiring(ctx))
	got, _ = h.store.GetAiring(ctx, e2.ID)
	require.Equal(t, domain.AiringExpired, got.Status)

	cat.mu.Lock()
	cat.info.NextEpisode, cat.info.NextAiringAt = 5, h.clock.Now().Add(time.Hour)
	cat.mu.Unlock()
	e3, ok, _ := h.svc.WatchAiring(ctx, 1, 100, 4)
	require.True(t, ok)
	require.NoError(t, h.svc.CancelAiring(ctx, e3.ID))
	got, _ = h.store.GetAiring(ctx, e3.ID)
	require.Equal(t, domain.AiringCancelled, got.Status)

	h.prefs[2] = application.PrefsValues{AutoTranslate: ptr(false)}
	_, ok, _ = h.svc.WatchAiring(ctx, 2, 100, 4)
	require.False(t, ok, "not for a profile with automatic translation off")
}
