package progress

import (
	"context"
	"errors"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/testmocks"
	"testing"

	"github.com/stretchr/testify/require"
)

// The use case calls the platform in use at each write, with the same arguments, and returns its
// error.
func TestProgressWritesThroughThePlatformInUse(t *testing.T) {
	first := testmocks.NewFakePlatformBuilder().Build()
	second := testmocks.NewFakePlatformBuilder().WithUpdateEntryProgressError(errors.New("offline")).Build()
	var current platform.Platform = first
	p := New(func() platform.Platform { return current })

	require.NoError(t, p.UpdateEpisodeProgress(context.Background(), 21, 3, new(12)))
	calls := first.UpdateEntryProgressCalls()
	require.Len(t, calls, 1)
	require.Equal(t, 21, calls[0].MediaID)
	require.Equal(t, 3, calls[0].Progress)
	require.Equal(t, 12, *calls[0].TotalEpisodes)

	current = second
	require.EqualError(t, p.UpdateEpisodeProgress(context.Background(), 21, 4, nil), "offline")
	require.Len(t, first.UpdateEntryProgressCalls(), 1)
}
