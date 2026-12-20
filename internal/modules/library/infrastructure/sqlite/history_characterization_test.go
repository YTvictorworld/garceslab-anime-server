package sqlite

import (
	"context"
	"errors"
	catalogsqlite "seanime/internal/modules/catalog/infrastructure/sqlite"
	"seanime/internal/modules/library/application/continuity"
	"seanime/internal/modules/profiles/application/avatars"
	profiles "seanime/internal/modules/profiles/contracts"
	profilessqlite "seanime/internal/modules/profiles/infrastructure/sqlite"
	"seanime/internal/modules/profiles/infrastructure/store"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Characterization tests of the per-profile watch history store (refactor step S-17c, which
// moves watch_history and episode_progress to the library module). They lock what the store
// does today, right or wrong, so the move can't change it unnoticed. Every test uses an
// in-memory profiles.db.

type historyEnv struct {
	db    *gorm.DB
	svc   *profilessqlite.Service
	store *HistoryStore
	clock time.Time
}

func newHistoryEnv(t *testing.T) *historyEnv {
	t.Helper()
	st, err := store.Open("", store.OtherTables{Library: LegacyProfilesDBTables(), Catalog: catalogsqlite.LegacyProfilesDBTables()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })
	svc, err := profilessqlite.New(st.Handle(), profilessqlite.Options{Avatars: avatars.MustLoad()})
	require.NoError(t, err)
	e := &historyEnv{db: st.DB(), svc: svc, clock: time.Unix(1_700_000_000, 0)}
	e.store = NewHistoryStore(st.DB())
	e.store.now = func() time.Time { return e.clock }
	return e
}

func (e *historyEnv) profile(t *testing.T, name string) (context.Context, *profiles.Profile) {
	t.Helper()
	p, err := e.svc.Create(context.Background(), profiles.CreateInput{Name: name, AvatarID: avatars.MustLoad().All()[0].ID})
	require.NoError(t, err)
	return profiles.WithProfile(context.Background(), p), p
}

func (e *historyEnv) watchRows(t *testing.T, pid int64) []watchHistoryRow {
	t.Helper()
	var rows []watchHistoryRow
	require.NoError(t, e.db.Where("profile_id = ?", pid).Order("media_id").Find(&rows).Error)
	return rows
}

func (e *historyEnv) progressRows(t *testing.T, pid int64) []episodeProgressRow {
	t.Helper()
	var rows []episodeProgressRow
	require.NoError(t, e.db.Where("profile_id = ?", pid).Order("media_id, episode_number").Find(&rows).Error)
	return rows
}

func item(mediaID, episode int, current, duration float64) *continuity.WatchHistoryItem {
	return &continuity.WatchHistoryItem{Kind: continuity.MediastreamKind, MediaId: mediaID, EpisodeNumber: episode,
		CurrentTime: current, Duration: duration}
}

// Without a profile in the context, reads are empty and never fail, writes fail with
// ErrNoProfile (a PROFILE_REQUIRED error), and Trim does nothing.
func TestHistoryCharacterizationWithoutProfile(t *testing.T) {
	e := newHistoryEnv(t)
	ctx := context.Background()

	all, err := e.store.All(ctx)
	require.NoError(t, err)
	assert.NotNil(t, all)
	assert.Empty(t, all)

	got, found, err := e.store.Get(ctx, 1)
	require.NoError(t, err)
	assert.False(t, found)
	assert.Nil(t, got)

	err = e.store.Set(ctx, item(1, 1, 10, 100))
	assert.ErrorIs(t, err, ErrNoProfile)
	assert.ErrorIs(t, err, profiles.ErrProfileRequired)
	assert.ErrorIs(t, e.store.Delete(ctx, 1), ErrNoProfile)
	assert.NoError(t, e.store.Trim(ctx, 0))

	rows, err := e.store.EpisodeProgress(ctx, 1)
	require.NoError(t, err)
	assert.NotNil(t, rows)
	assert.Empty(t, rows)
}

// A nil item or a media id <= 0 is refused; the profile check comes first.
func TestHistoryCharacterizationSetRefusesInvalidItems(t *testing.T) {
	e := newHistoryEnv(t)
	ctx, _ := e.profile(t, "Ana")

	assert.EqualError(t, e.store.Set(ctx, nil), "history: invalid item")
	assert.EqualError(t, e.store.Set(ctx, item(0, 1, 10, 100)), "history: invalid item")
	assert.EqualError(t, e.store.Set(ctx, item(-3, 1, 10, 100)), "history: invalid item")
	assert.ErrorIs(t, e.store.Set(context.Background(), nil), ErrNoProfile)
}

// Set writes one watch_history row per media (the last episode) and one episode_progress row per
// episode, in seconds (sub-second parts of the times are lost). Zero times take the store's clock.
func TestHistoryCharacterizationSetWritesBothTables(t *testing.T) {
	e := newHistoryEnv(t)
	ctx, p := e.profile(t, "Ana")

	in := item(21, 3, 600, 1440)
	in.Filepath = "/anime/show/ep3.mkv"
	in.TimeAdded = time.Unix(1_600_000_000, 900_000_000)
	require.NoError(t, e.store.Set(ctx, in))

	rows := e.watchRows(t, p.ID)
	require.Len(t, rows, 1)
	assert.Equal(t, watchHistoryRow{ProfileID: p.ID, MediaID: 21, EpisodeNumber: 3, Kind: "mediastream",
		Filepath: new("/anime/show/ep3.mkv"), PositionSec: 600, Duration: 1440,
		TimeAdded: 1_600_000_000, TimeUpdated: e.clock.Unix()}, rows[0])

	prog := e.progressRows(t, p.ID)
	require.Len(t, prog, 1)
	assert.Equal(t, episodeProgressRow{ProfileID: p.ID, MediaID: 21, EpisodeNumber: 3, PositionSec: 600, Duration: 1440,
		Completed: false, UpdatedAt: e.clock.Unix()}, prog[0])

	got, found, err := e.store.Get(ctx, 21)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, &continuity.WatchHistoryItem{Kind: continuity.MediastreamKind, Filepath: "/anime/show/ep3.mkv", MediaId: 21,
		EpisodeNumber: 3, CurrentTime: 600, Duration: 1440, TimeAdded: time.Unix(1_600_000_000, 0),
		TimeUpdated: e.clock}, got)
}

// A second Set of the same media replaces the episode, kind, file, position, duration and
// update time, but keeps the first time_added (even when the item carries another one). An
// empty file path is stored as NULL, so it clears the previous path. Every episode keeps its own
// episode_progress row.
func TestHistoryCharacterizationSetUpsertsPerMediaAndPerEpisode(t *testing.T) {
	e := newHistoryEnv(t)
	ctx, p := e.profile(t, "Ana")

	first := item(21, 1, 100, 1400)
	first.Filepath = "/anime/ep1.mkv"
	require.NoError(t, e.store.Set(ctx, first))
	addedAt := e.clock.Unix()

	e.clock = e.clock.Add(time.Hour)
	second := item(21, 2, 300, 1500)
	second.Kind = continuity.ExternalPlayerKind
	second.TimeAdded = time.Unix(42, 0)
	require.NoError(t, e.store.Set(ctx, second))

	rows := e.watchRows(t, p.ID)
	require.Len(t, rows, 1)
	assert.Equal(t, 2, rows[0].EpisodeNumber)
	assert.Equal(t, "external_player", rows[0].Kind)
	assert.Nil(t, rows[0].Filepath, "an empty path clears the stored one")
	assert.Equal(t, 300.0, rows[0].PositionSec)
	assert.Equal(t, 1500.0, rows[0].Duration)
	assert.Equal(t, addedAt, rows[0].TimeAdded, "time_added is never updated")
	assert.Equal(t, e.clock.Unix(), rows[0].TimeUpdated)

	prog := e.progressRows(t, p.ID)
	require.Len(t, prog, 2)
	assert.Equal(t, 1, prog[0].EpisodeNumber)
	assert.Equal(t, 100.0, prog[0].PositionSec)
	assert.Equal(t, 2, prog[1].EpisodeNumber)
	assert.Equal(t, 300.0, prog[1].PositionSec)
}

// An episode is "completed" in episode_progress when position/duration >= 0.9 (continuity's
// IgnoreRatioThreshold); with no duration it never is. Once completed it stays completed:
// watching it again from the start keeps the flag (regression test for #221: it was cleared).
func TestHistoryCharacterizationCompletedFlag(t *testing.T) {
	e := newHistoryEnv(t)
	ctx, p := e.profile(t, "Ana")

	cases := []struct {
		episode  int
		current  float64
		duration float64
		want     bool
	}{
		{1, 899, 1000, false},
		{2, 900, 1000, true},
		{3, 1200, 1000, true},
		{4, 500, 0, false},
	}
	for _, c := range cases {
		require.NoError(t, e.store.Set(ctx, item(30, c.episode, c.current, c.duration)))
	}
	prog := e.progressRows(t, p.ID)
	require.Len(t, prog, len(cases))
	for i, c := range cases {
		assert.Equal(t, c.want, prog[i].Completed, "episode %d", c.episode)
	}
	assert.Equal(t, 0.9, CompletedRatio)

	require.NoError(t, e.store.Set(ctx, item(30, 2, 10, 1000)))
	rows, err := e.store.EpisodeProgress(ctx, 30)
	require.NoError(t, err)
	assert.True(t, rows[1].Completed, "a rewatch from the start keeps the completed flag")
	assert.Equal(t, 10.0, rows[1].PositionSec)
}

// EpisodeProgress lists one media's episodes in episode order, only for the profile in ctx.
func TestHistoryCharacterizationEpisodeProgressIsPerProfileAndOrdered(t *testing.T) {
	e := newHistoryEnv(t)
	ctxA, _ := e.profile(t, "Ana")
	ctxB, _ := e.profile(t, "Bruno")

	for _, ep := range []int{5, 1, 3} {
		require.NoError(t, e.store.Set(ctxA, item(40, ep, 10, 100)))
	}
	require.NoError(t, e.store.Set(ctxA, item(41, 2, 10, 100)))
	require.NoError(t, e.store.Set(ctxB, item(40, 9, 10, 100)))

	rows, err := e.store.EpisodeProgress(ctxA, 40)
	require.NoError(t, err)
	var eps []int
	for _, r := range rows {
		eps = append(eps, r.EpisodeNumber)
	}
	assert.Equal(t, []int{1, 3, 5}, eps)

	rows, err = e.store.EpisodeProgress(ctxB, 40)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, 9, rows[0].EpisodeNumber)

	all, err := e.store.All(ctxB)
	require.NoError(t, err)
	assert.Len(t, all, 1)
	assert.Contains(t, all, 40)
}

// Delete removes the media's watch_history row and its episode_progress rows, of that profile
// only (regression test for #221: the episode_progress rows stayed).
func TestHistoryCharacterizationDeleteRemovesEpisodeProgress(t *testing.T) {
	e := newHistoryEnv(t)
	ctxA, a := e.profile(t, "Ana")
	ctxB, b := e.profile(t, "Bruno")

	require.NoError(t, e.store.Set(ctxA, item(50, 1, 10, 100)))
	require.NoError(t, e.store.Set(ctxB, item(50, 1, 10, 100)))

	require.NoError(t, e.store.Delete(ctxA, 50))
	require.NoError(t, e.store.Delete(ctxA, 999), "deleting a media that isn't there is not an error")

	_, found, err := e.store.Get(ctxA, 50)
	require.NoError(t, err)
	assert.False(t, found)
	assert.Empty(t, e.progressRows(t, a.ID), "episode_progress goes with the media")
	assert.Len(t, e.progressRows(t, b.ID), 1, "the other profile keeps its episode_progress")
	assert.Len(t, e.watchRows(t, b.ID), 1, "the other profile keeps its row")
}

// Trim keeps the max most recently updated media of the profile (ties: the higher media id is
// kept) and deletes the rest, all at once; max 0 empties the history. Other profiles and
// episode_progress are untouched.
func TestHistoryCharacterizationTrim(t *testing.T) {
	e := newHistoryEnv(t)
	ctxA, a := e.profile(t, "Ana")
	ctxB, b := e.profile(t, "Bruno")

	base := e.clock
	for i, media := range []int{61, 62, 63, 64} {
		e.clock = base.Add(time.Duration(i) * time.Minute)
		require.NoError(t, e.store.Set(ctxA, item(media, 1, 10, 100)))
	}
	e.clock = base.Add(3 * time.Minute) // same update time as 64
	require.NoError(t, e.store.Set(ctxA, item(60, 1, 10, 100)))
	require.NoError(t, e.store.Set(ctxB, item(61, 1, 10, 100)))

	require.NoError(t, e.store.Trim(ctxA, 2))
	var kept []int
	for _, r := range e.watchRows(t, a.ID) {
		kept = append(kept, r.MediaID)
	}
	assert.Equal(t, []int{60, 64}, kept, "64 and 60 share the newest time; then 63 loses to them")

	require.NoError(t, e.store.Trim(ctxA, 0))
	assert.Empty(t, e.watchRows(t, a.ID))
	assert.Len(t, e.progressRows(t, a.ID), 5)
	assert.Len(t, e.watchRows(t, b.ID), 1)
}

// Removing a profile removes its watch_history and episode_progress rows through the
// ON DELETE CASCADE of profiles.db (the documented exception of the table ownership rule).
func TestHistoryCharacterizationProfileRemovalCascades(t *testing.T) {
	e := newHistoryEnv(t)
	ctx, p := e.profile(t, "Ana")
	require.NoError(t, e.store.Set(ctx, item(70, 1, 10, 100)))

	require.NoError(t, e.db.Exec("DELETE FROM profiles WHERE id = ?", p.ID).Error)
	assert.Empty(t, e.watchRows(t, p.ID))
	assert.Empty(t, e.progressRows(t, p.ID))
}

// A database error reaches the caller of every method.
func TestHistoryCharacterizationDatabaseErrors(t *testing.T) {
	e := newHistoryEnv(t)
	ctx, _ := e.profile(t, "Ana")
	require.NoError(t, e.db.Exec("DROP TABLE episode_progress").Error)

	err := e.store.Set(ctx, item(80, 1, 10, 100))
	require.Error(t, err)
	_, found, gerr := e.store.Get(ctx, 80)
	require.NoError(t, gerr)
	assert.False(t, found, "the watch_history write is rolled back with the failed episode_progress one")
	_, err = e.store.EpisodeProgress(ctx, 80)
	assert.Error(t, err)

	require.NoError(t, e.db.Exec("DROP TABLE watch_history").Error)
	_, err = e.store.All(ctx)
	assert.Error(t, err)
	_, _, err = e.store.Get(ctx, 80)
	assert.Error(t, err)
	assert.Error(t, e.store.Delete(ctx, 80))
	assert.Error(t, e.store.Trim(ctx, 1))
	assert.False(t, errors.Is(err, ErrNoProfile))
}
