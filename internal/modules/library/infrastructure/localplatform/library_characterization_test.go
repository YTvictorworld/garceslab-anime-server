package localplatform_test

import (
	"seanime/internal/catalog/customsource"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/library/infrastructure/localplatform"
	"seanime/internal/profiles/profilestest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Characterization tests of the per-profile lists (refactor step S-17c moves list_entries,
// custom_lists, favourites and activity_log to the library module). They add to the tests next
// to them what those don't lock yet, as it is today, on an in-memory profiles.db.

// Deleting by entry id must match the media id given with it: an entry id of another anime, or of
// another profile, is "not found" and nothing is deleted (regression test for #220: the media id
// was ignored and the entry of the id went, whatever anime it was). An entry id alone (media id
// 0) still deletes that entry.
func TestLibraryCharacterizationDeleteByEntryIDChecksTheMedia(t *testing.T) {
	e := newEnv(t)
	ana := e.profile(t, "Ana")
	lp, ctx := e.platform(ana)
	bruno, bctx := e.platform(e.profile(t, "Bruno"))

	require.NoError(t, lp.UpdateEntry(ctx, profilestest.MediaAlpha, status(anilist.MediaListStatusCurrent), nil, nil, nil, nil))
	require.NoError(t, lp.UpdateEntry(ctx, profilestest.MediaDelta, status(anilist.MediaListStatusPlanning), nil, nil, nil, nil))
	alpha, err := lp.Entry(ctx, profilestest.MediaAlpha)
	require.NoError(t, err)

	assert.ErrorIs(t, bruno.DeleteEntry(bctx, profilestest.MediaAlpha, int(alpha.ID)), localplatform.ErrMediaNotFound)

	assert.ErrorIs(t, lp.DeleteEntry(ctx, profilestest.MediaDelta, int(alpha.ID)), localplatform.ErrMediaNotFound)
	_, err = lp.Entry(ctx, profilestest.MediaAlpha)
	assert.NoError(t, err, "the entry of the id stays")
	_, err = lp.Entry(ctx, profilestest.MediaDelta)
	assert.NoError(t, err, "the media named in the call stays")
	assert.Equal(t, []string{"added"}, activityKinds(t, e.db, ana.ID, profilestest.MediaAlpha))

	require.NoError(t, lp.DeleteEntry(ctx, 0, int(alpha.ID)))
	_, err = lp.Entry(ctx, profilestest.MediaAlpha)
	assert.ErrorIs(t, err, localplatform.ErrMediaNotFound)
	assert.Equal(t, []string{"added", "deleted"}, activityKinds(t, e.db, ana.ID, profilestest.MediaAlpha))
}

// Entries lists the profile's anime entries, the most recently changed first.
func TestLibraryCharacterizationEntriesOrder(t *testing.T) {
	e := newEnv(t)
	lp, ctx := e.platform(e.profile(t, "Ana"))

	for i, id := range []int{profilestest.MediaAlpha, profilestest.MediaDelta, profilestest.MediaGamma} {
		e.now = e.now.Add(timeStep(i))
		require.NoError(t, lp.UpdateEntry(ctx, id, status(anilist.MediaListStatusPlanning), nil, nil, nil, nil))
	}
	e.now = e.now.Add(timeStep(9))
	require.NoError(t, lp.UpdateEntryProgress(ctx, profilestest.MediaAlpha, 2, nil))

	rows, err := lp.Entries(ctx)
	require.NoError(t, err)
	var ids []int
	for _, r := range rows {
		ids = append(ids, r.MediaID)
	}
	assert.Equal(t, []int{profilestest.MediaAlpha, profilestest.MediaGamma, profilestest.MediaDelta}, ids)
}

// Extension (custom source) media are refused by every list write, before any hook.
func TestLibraryCharacterizationCustomSourcesAreRefused(t *testing.T) {
	e := newEnv(t)
	lp, ctx := e.platform(e.profile(t, "Ana"))
	extensionMedia := customsource.GenerateMediaId(1, 0)
	require.True(t, customsource.IsExtensionId(extensionMedia+5))

	assert.ErrorIs(t, lp.UpdateEntry(ctx, extensionMedia+5, status(anilist.MediaListStatusPlanning), nil, nil, nil, nil), localplatform.ErrCustomSourceUnsupported)
	assert.ErrorIs(t, lp.UpdateEntryProgress(ctx, extensionMedia+5, 1, nil), localplatform.ErrCustomSourceUnsupported)
	assert.ErrorIs(t, lp.UpdateEntryRepeat(ctx, extensionMedia+5, 1), localplatform.ErrCustomSourceUnsupported)
	assert.ErrorIs(t, lp.DeleteEntry(ctx, extensionMedia+5, 0), localplatform.ErrCustomSourceUnsupported)
	require.NoError(t, lp.AddMediaToCollection(ctx, []int{extensionMedia + 5}), "skipped without an error")
	rows, err := lp.Entries(ctx)
	require.NoError(t, err)
	assert.Empty(t, rows)
}

// The collection is built once and then served from memory until a write or a bypass; the
// relations variant has the same lists; the refresh rebuilds it.
func TestLibraryCharacterizationCollectionCacheAndVariants(t *testing.T) {
	e := newEnv(t)
	lp, ctx := e.platform(e.profile(t, "Ana"))
	require.NoError(t, lp.UpdateEntry(ctx, profilestest.MediaAlpha, status(anilist.MediaListStatusCurrent), nil, new(3), nil, nil))

	first, err := lp.GetAnimeCollection(ctx, false)
	require.NoError(t, err)
	second, err := lp.GetAnimeCollection(ctx, false)
	require.NoError(t, err)
	assert.Same(t, first, second, "served from memory")

	bypass, err := lp.GetAnimeCollection(ctx, true)
	require.NoError(t, err)
	assert.NotSame(t, first, bypass)

	refreshed, err := lp.RefreshAnimeCollection(ctx)
	require.NoError(t, err)
	assert.NotSame(t, bypass, refreshed)
	_, ok := refreshed.GetListEntryFromAnimeId(profilestest.MediaAlpha)
	assert.True(t, ok)

	rel, err := lp.GetAnimeCollectionWithRelations(ctx)
	require.NoError(t, err)
	require.Len(t, rel.MediaListCollection.Lists, 1)
	assert.Equal(t, profilestest.MediaAlpha, rel.MediaListCollection.Lists[0].Entries[0].Media.ID)

	raw, err := lp.GetRawAnimeCollection(ctx, false)
	require.NoError(t, err)
	raw2, err := lp.GetRawAnimeCollection(ctx, false)
	require.NoError(t, err)
	assert.Same(t, raw, raw2)
}

// The platform's account methods do nothing, and the anime metadata comes from the shared
// metadata service (the same answer for every profile).
func TestLibraryCharacterizationAccountMethodsAndMetadata(t *testing.T) {
	e := newEnv(t)
	ana := e.profile(t, "Ana")
	lp, ctx := e.platform(ana)
	bruno, bctx := e.platform(e.profile(t, "Bruno"))

	assert.Equal(t, ana.ID, lp.ProfileID())
	assert.NotPanics(t, func() {
		lp.SetUsername("someone")
		lp.Close()
		lp.ClearCache()
	})
	assert.NotNil(t, lp.GetAnilistClient())

	a, err := lp.GetAnime(ctx, profilestest.MediaDelta)
	require.NoError(t, err)
	b, err := bruno.GetAnime(bctx, profilestest.MediaDelta)
	require.NoError(t, err)
	assert.Equal(t, a.ID, b.ID)
	assert.Equal(t, "Fixture Delta", *a.Title.English)

	m, err := lp.RefreshMangaCollection(ctx)
	require.NoError(t, err)
	assert.Empty(t, m.MediaListCollection.Lists)
}

func timeStep(i int) time.Duration { return time.Duration(i+1) * time.Minute }
