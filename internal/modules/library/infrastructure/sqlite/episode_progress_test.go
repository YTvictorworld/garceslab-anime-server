package sqlite

import (
	"context"
	continuitycontract "seanime/internal/modules/library/contracts/continuity"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The per-episode positions the TV reads to resume each episode (#51): opening episode 5 must not
// lose the position saved in episode 6, and one profile never sees another's positions.

func TestEpisodeProgressForKeepsEachEpisodesPosition(t *testing.T) {
	e := newHistoryEnv(t)
	ctx, _ := e.profile(t, "Ana")

	require.NoError(t, e.store.Set(ctx, item(21, 6, 700, 1400)))
	e.clock = e.clock.Add(time.Minute)
	require.NoError(t, e.store.Set(ctx, item(21, 5, 30, 1400)))
	e.clock = e.clock.Add(time.Minute)
	require.NoError(t, e.store.Set(ctx, item(21, 1, 1300, 1400)))
	require.NoError(t, e.store.Set(ctx, item(33, 2, 50, 1000)))

	got, err := e.store.EpisodeProgressFor(ctx, []int{21, 33, 99})
	require.NoError(t, err)
	start := time.Unix(1_700_000_000, 0)
	assert.Equal(t, continuitycontract.EpisodeProgressByMedia{
		21: {
			{EpisodeNumber: 1, PositionSec: 1300, Duration: 1400, Completed: true, UpdatedAt: start.Add(2 * time.Minute).Unix()},
			{EpisodeNumber: 5, PositionSec: 30, Duration: 1400, Completed: false, UpdatedAt: start.Add(time.Minute).Unix()},
			{EpisodeNumber: 6, PositionSec: 700, Duration: 1400, Completed: false, UpdatedAt: start.Unix()},
		},
		33: {{EpisodeNumber: 2, PositionSec: 50, Duration: 1000, UpdatedAt: start.Add(2 * time.Minute).Unix()}},
		99: {},
	}, got, "every episode keeps its own position, sorted by episode; a media without positions has an empty list")

	// The per-media history row moved to episode 1, the per-episode ones did not change.
	one, found, err := e.store.Get(ctx, 21)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, 1, one.EpisodeNumber)
}

func TestEpisodeProgressForIsPerProfile(t *testing.T) {
	e := newHistoryEnv(t)
	ctxA, _ := e.profile(t, "Ana")
	ctxB, _ := e.profile(t, "Bruno")

	require.NoError(t, e.store.Set(ctxA, item(21, 6, 700, 1400)))
	require.NoError(t, e.store.Set(ctxB, item(21, 2, 100, 1400)))

	a, err := e.store.EpisodeProgressFor(ctxA, []int{21})
	require.NoError(t, err)
	require.Len(t, a[21], 1)
	assert.Equal(t, 6, a[21][0].EpisodeNumber)

	b, err := e.store.EpisodeProgressFor(ctxB, []int{21})
	require.NoError(t, err)
	require.Len(t, b[21], 1)
	assert.Equal(t, 2, b[21][0].EpisodeNumber)

	none, err := e.store.EpisodeProgressFor(context.Background(), []int{21})
	require.NoError(t, err)
	assert.Equal(t, continuitycontract.EpisodeProgressByMedia{21: {}}, none, "without a profile: no positions")
}

func TestEpisodeProgressForEmpty(t *testing.T) {
	e := newHistoryEnv(t)
	ctx, _ := e.profile(t, "Ana")

	got, err := e.store.EpisodeProgressFor(ctx, nil)
	require.NoError(t, err)
	assert.Empty(t, got)

	got, err = e.store.EpisodeProgressFor(ctx, []int{5})
	require.NoError(t, err)
	assert.Equal(t, continuitycontract.EpisodeProgressByMedia{5: {}}, got)
	assert.NotNil(t, got[5], "an empty list, not null, in JSON")
}

// Reading the positions writes nothing.
func TestEpisodeProgressForIsReadOnly(t *testing.T) {
	e := newHistoryEnv(t)
	ctx, p := e.profile(t, "Ana")
	require.NoError(t, e.store.Set(ctx, item(21, 6, 700, 1400)))
	before := e.progressRows(t, p.ID)
	beforeHistory := e.watchRows(t, p.ID)

	e.clock = e.clock.Add(time.Hour)
	_, err := e.store.EpisodeProgressFor(ctx, []int{21, 22})
	require.NoError(t, err)

	assert.Equal(t, before, e.progressRows(t, p.ID))
	assert.Equal(t, beforeHistory, e.watchRows(t, p.ID))
}
