package continuity

import (
	"context"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Regression test for #222: the plugin hooks ran while the manager held its lock, so a hook that
// read the watch history (here from "item requested" and "item updated") blocked forever.
func TestContinuityHooksMayReadTheHistory(t *testing.T) {
	hm := useTestHookManager(t)
	m, s := newStoreTestManager(t)
	m.hooks = hm
	m.SetSettings(&Settings{WatchContinuityEnabled: true})
	m.SetExternalPlayerEpisodeDetails(&ExternalPlayerEpisodeDetails{MediaId: 5, EpisodeNumber: 1})

	var seen []int
	hm.OnWatchHistoryItemRequested().BindFunc(func(r hook_resolver.Resolver) error {
		e := r.(*WatchHistoryItemRequestedEvent)
		seen = append(seen, len(m.GetWatchHistory()))
		return e.Next()
	})
	hm.OnWatchHistoryItemUpdated().BindFunc(func(r hook_resolver.Resolver) error {
		e := r.(*WatchHistoryItemUpdatedEvent)
		resp := m.GetWatchHistoryItemCtx(context.Background(), e.WatchHistoryItem.MediaId)
		require.NotNil(t, resp)
		return e.Next()
	})

	done := make(chan error, 1)
	go func() {
		err := m.UpdateWatchHistoryItem(&UpdateWatchHistoryItemOptions{MediaId: 4, EpisodeNumber: 1, CurrentTime: 50, Duration: 100})
		_ = m.GetWatchHistoryItem(4)
		m.UpdateExternalPlayerEpisodeWatchHistoryItem(30, 100)
		_ = m.GetExternalPlayerEpisodeWatchHistoryItem("", true, 1, 5)
		done <- err
	}()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("a hook that reads the watch history blocked the manager")
	}
	require.NotEmpty(t, seen)
	require.NotNil(t, s.get(4))
	require.NotNil(t, s.get(5))
}
