package playbackmanager

import (
	"context"
	"testing"

	"seanime/internal/testmocks"

	"github.com/stretchr/testify/require"
)

type recordingProgress struct{ calls [][3]int }

func (r *recordingProgress) UpdateEpisodeProgress(_ context.Context, mediaID int, progress int, total *int) error {
	r.calls = append(r.calls, [3]int{mediaID, progress, *total})
	return nil
}

// With the library's Progress contract, a sync writes through it and not through the platform.
func TestProgressSyncUsesTheLibraryContract(t *testing.T) {
	h := newPlaybackManagerTestWrapper(t)
	rec := &recordingProgress{}
	h.playbackManager.progress = rec
	h.streamState(testmocks.NewBaseAnimeBuilder(401, "Contract").WithEpisodes(10).Build(), 3)

	require.NoError(t, h.playbackManager.SyncCurrentProgress())
	require.Equal(t, [][3]int{{401, 3, 10}}, rec.calls)
	require.Empty(t, h.platform.UpdateEntryProgressCalls())
	require.Equal(t, 2, h.refreshCalls)
}
