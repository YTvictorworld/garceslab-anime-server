package continuity

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeEpisodeStore is a HistoryStore that also keeps per-episode positions.
type fakeEpisodeStore struct {
	HistoryStore
	got   EpisodeProgressByMedia
	err   error
	calls [][]int
}

func (s *fakeEpisodeStore) EpisodeProgressFor(_ context.Context, ids []int) (EpisodeProgressByMedia, error) {
	s.calls = append(s.calls, ids)
	return s.got, s.err
}

// The upstream file cache storage keeps no per-episode positions: every media gets an empty list.
func TestGetEpisodeProgressCtxFileCacheStoreIsEmpty(t *testing.T) {
	manager, _ := newHistoryTestManager(t)
	require.NoError(t, manager.UpdateWatchHistoryItem(&UpdateWatchHistoryItemOptions{Kind: OnlinestreamKind, MediaId: 7, EpisodeNumber: 2, CurrentTime: 30, Duration: 100}))

	got, err := manager.GetEpisodeProgressCtx(t.Context(), []int{7, 8})
	require.NoError(t, err)
	assert.Equal(t, EpisodeProgressByMedia{7: {}, 8: {}}, got)

	got, err = manager.GetEpisodeProgressCtx(t.Context(), nil)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestGetEpisodeProgressCtxReadsTheStore(t *testing.T) {
	manager, _ := newHistoryTestManager(t)
	store := &fakeEpisodeStore{got: EpisodeProgressByMedia{
		7: {{EpisodeNumber: 5, PositionSec: 30}, {EpisodeNumber: 6, PositionSec: 700}},
		// An ID nobody asked for never reaches the answer.
		9: {{EpisodeNumber: 1}},
	}}
	manager.SetHistoryStore(store, nil, nil)

	got, err := manager.GetEpisodeProgressCtx(t.Context(), []int{7, 8})
	require.NoError(t, err)
	assert.Equal(t, EpisodeProgressByMedia{
		7: {{EpisodeNumber: 5, PositionSec: 30}, {EpisodeNumber: 6, PositionSec: 700}},
		8: {},
	}, got)
	assert.Equal(t, [][]int{{7, 8}}, store.calls)

	store.err = errors.New("disk")
	_, err = manager.GetEpisodeProgressCtx(t.Context(), []int{7})
	assert.EqualError(t, err, "disk")
}
