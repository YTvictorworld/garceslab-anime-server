package library

import (
	"context"
	"path/filepath"
	"seanime/internal/modules/catalog/contracts/platform"
	continuity "seanime/internal/modules/library/contracts/continuity"
	"seanime/internal/profiles"
	"seanime/internal/profiles/avatars"
	"seanime/internal/profiles/store"
	"seanime/internal/testmocks"
	"seanime/internal/util"
	"seanime/internal/util/filecache"
	"testing"

	"github.com/stretchr/testify/require"
)

// The constructors host passes to core.NewApp build working pieces: the continuity manager on
// the file cache, the per-profile history store plugged into it, and the progress contract.
func TestModuleConstructors(t *testing.T) {
	cacher, err := filecache.NewCacher(filepath.Join(t.TempDir(), "cache"))
	require.NoError(t, err)
	m := NewContinuity(cacher, util.NewLogger(), nil)
	m.SetSettings(&continuity.Settings{WatchContinuityEnabled: true})
	require.NoError(t, m.UpdateWatchHistoryItem(&continuity.UpdateWatchHistoryItemOptions{MediaId: 1, EpisodeNumber: 2, CurrentTime: 50, Duration: 100}))
	require.True(t, m.GetWatchHistoryItem(1).Found, "the file cache history works without profiles")

	st, err := store.Open("")
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })
	svc, err := profiles.New(st, profiles.Options{})
	require.NoError(t, err)
	p, err := svc.Create(context.Background(), profiles.CreateInput{Name: "Ana", AvatarID: avatars.Catalog()[0].ID})
	require.NoError(t, err)
	m.SetHistoryStore(NewProfileHistory(svc), context.Background, nil)
	ctx := profiles.WithProfile(context.Background(), p)
	require.NoError(t, m.UpdateWatchHistoryItemCtx(ctx, &continuity.UpdateWatchHistoryItemOptions{MediaId: 7, EpisodeNumber: 1, CurrentTime: 50, Duration: 100}))
	require.True(t, m.GetWatchHistoryItemCtx(ctx, 7).Found)
	require.False(t, m.GetWatchHistoryItemCtx(ctx, 1).Found, "the profile store replaced the file cache")

	fake := testmocks.NewFakePlatformBuilder().Build()
	require.NoError(t, NewProgress(func() platform.Platform { return fake }).UpdateEpisodeProgress(ctx, 7, 1, nil))
	require.Len(t, fake.UpdateEntryProgressCalls(), 1)
	require.NotNil(t, New(Deps{}))
}
