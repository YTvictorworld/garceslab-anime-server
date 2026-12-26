package library

import (
	"context"
	"path/filepath"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/platform"
	catalogsqlite "seanime/internal/modules/catalog/infrastructure/sqlite"
	continuity "seanime/internal/modules/library/contracts/continuity"
	lists "seanime/internal/modules/library/contracts/lists"
	librarysqlite "seanime/internal/modules/library/infrastructure/sqlite"
	"seanime/internal/modules/profiles/application/avatars"
	profiles "seanime/internal/modules/profiles/contracts"
	profilessqlite "seanime/internal/modules/profiles/infrastructure/sqlite"
	"seanime/internal/modules/profiles/infrastructure/store"
	"seanime/internal/profiles/metadata"
	"seanime/internal/profiles/profilestest"
	"seanime/internal/testmocks"
	"seanime/internal/testutil"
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
	m := NewContinuity(cacher, util.NewLogger(), nil, nil, nil)
	m.SetSettings(&continuity.Settings{WatchContinuityEnabled: true})
	require.NoError(t, m.UpdateWatchHistoryItem(&continuity.UpdateWatchHistoryItemOptions{MediaId: 1, EpisodeNumber: 2, CurrentTime: 50, Duration: 100}))
	require.True(t, m.GetWatchHistoryItem(1).Found, "the file cache history works without profiles")

	st, err := store.Open("", store.OtherTables{Library: librarysqlite.LegacyProfilesDBTables(), Catalog: catalogsqlite.LegacyProfilesDBTables()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })
	svc, err := profilessqlite.New(st.Handle(), profilessqlite.Options{Avatars: avatars.MustLoad()})
	require.NoError(t, err)
	p, err := svc.Create(context.Background(), profiles.CreateInput{Name: "Ana", AvatarID: avatars.MustLoad().All()[0].ID})
	require.NoError(t, err)
	m.SetHistoryStore(NewProfileHistory(st.Handle()), context.Background, nil)
	ctx := profiles.WithProfile(context.Background(), p)
	require.NoError(t, m.UpdateWatchHistoryItemCtx(ctx, &continuity.UpdateWatchHistoryItemOptions{MediaId: 7, EpisodeNumber: 1, CurrentTime: 50, Duration: 100}))
	require.True(t, m.GetWatchHistoryItemCtx(ctx, 7).Found)
	require.False(t, m.GetWatchHistoryItemCtx(ctx, 1).Found, "the profile store replaced the file cache")

	fake := testmocks.NewFakePlatformBuilder().Build()
	require.NoError(t, NewProgress(func() platform.Platform { return fake }).UpdateEpisodeProgress(ctx, 7, 1, nil))
	require.Len(t, fake.UpdateEntryProgressCalls(), 1)
	require.NotNil(t, New(Deps{}))
}

// NewProfileLists builds the per-profile lists behind the contract: one list per profile, none
// for "no profile", the union over the profiles that aren't in the trash (asked to the profiles
// service), and NewPlaylists the playlist queries (refactor step S-17d).
func TestProfileListsAndPlaylistsConstructors(t *testing.T) {
	st, err := store.Open("", store.OtherTables{Library: librarysqlite.LegacyProfilesDBTables(), Catalog: catalogsqlite.LegacyProfilesDBTables()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })
	svc, err := profilessqlite.New(st.Handle(), profilessqlite.Options{Avatars: avatars.MustLoad()})
	require.NoError(t, err)
	fake := profilestest.NewFakeAnilist(t)
	meta, err := metadata.New(metadata.Options{Client: fake, Snapshots: catalogsqlite.NewSnapshots(st.DB())})
	require.NoError(t, err)
	l := NewProfileLists(st.Handle(), svc, meta, fake, nil, nil, nil)
	require.Nil(t, l.For(0))

	ana, err := svc.Create(context.Background(), profiles.CreateInput{Name: "Ana", AvatarID: avatars.MustLoad().All()[0].ID})
	require.NoError(t, err)
	bob, err := svc.Create(context.Background(), profiles.CreateInput{Name: "Bob", AvatarID: avatars.MustLoad().All()[0].ID})
	require.NoError(t, err)
	ctxA := profiles.WithProfile(context.Background(), ana)
	ctxB := profiles.WithProfile(context.Background(), bob)
	require.NoError(t, l.For(ana.ID).EditEntry(ctxA, profilestest.MediaAlpha, lists.ProfileEntryEdit{Status: new("CURRENT")}))
	require.NoError(t, l.For(bob.ID).EditEntry(ctxB, profilestest.MediaDelta, lists.ProfileEntryEdit{Status: new("PLANNING")}))
	require.Equal(t, ana.ID, l.For(ana.ID).ProfileID())

	union, err := l.UnionAnimeCollection(context.Background())
	require.NoError(t, err)
	_, ok := union.GetListEntryFromAnimeId(profilestest.MediaDelta)
	require.True(t, ok)
	require.NoError(t, svc.Delete(context.Background(), bob.ID))
	union, err = l.UnionAnimeCollection(context.Background())
	require.NoError(t, err)
	_, ok = union.GetListEntryFromAnimeId(profilestest.MediaDelta)
	require.False(t, ok, "a profile in the trash drops out of the union")

	database, err := testutil.OpenDatabase(t.TempDir(), "library_module_test", util.NewLogger())
	require.NoError(t, err)
	pl := NewPlaylists(database)
	require.NoError(t, pl.SavePlaylist(anime.NewPlaylist("Weekend")))
	all, err := pl.GetPlaylists()
	require.NoError(t, err)
	require.Len(t, all, 1)
	require.NoError(t, pl.DeletePlaylist(all[0].DbId))
}
