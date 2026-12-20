package anime_test

// The schedule tests read the AniList collection the same way the library entries tests do
// (internal/library/entries/test_wrapper_test.go, where these helpers come from): the fixture
// AniList client behind the real AniList platform.

import (
	"seanime/internal/catalog/anilist_platform"
	"seanime/internal/catalog/anilistcache"
	"seanime/internal/modules/catalog/contracts/anilist"
	extbank "seanime/internal/modules/extensions/application/bank"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/testutil"
	"seanime/internal/testutil/anilistfixture"
	"seanime/internal/util"
	"testing"

	"github.com/stretchr/testify/require"
)

type animeTestWrapper struct {
	animeCollection *anilist.AnimeCollection
}

func newAnimeTestWrapper(t *testing.T) *animeTestWrapper {
	t.Helper()

	env := testutil.NewTestEnv(t)
	logger := util.NewLogger()
	database := env.MustNewDatabase(logger)
	anilistClient := anilistfixture.NewTestAnilistClient()
	anilistPlatform := anilist_platform.NewAnilistPlatformWithHooks(nil, anilistcache.NewHealth(), util.NewRef(anilistClient), util.NewRef[extension.UnifiedBank](extbank.NewStandalone()), logger, database)
	animeCollection, err := anilistPlatform.GetAnimeCollection(t.Context(), false)
	require.NoError(t, err)

	return &animeTestWrapper{animeCollection: animeCollection}
}

func patchAnimeCollectionEntry(t *testing.T, collection *anilist.AnimeCollection, mediaID int, patch anilistfixture.AnimeCollectionEntryPatch) *anilist.AnimeListEntry {
	t.Helper()
	anilistfixture.PatchAnimeCollectionEntry(collection, mediaID, patch)
	return findCollectionEntryByMediaID(t, collection, mediaID)
}

func patchCollectionEntryFormat(t *testing.T, collection *anilist.AnimeCollection, mediaID int, format anilist.MediaFormat) {
	t.Helper()
	entry := findCollectionEntryByMediaID(t, collection, mediaID)
	entry.Media.Format = &format
}

func patchCollectionEntryEpisodeCount(t *testing.T, collection *anilist.AnimeCollection, mediaID int, episodeCount int) {
	t.Helper()
	entry := findCollectionEntryByMediaID(t, collection, mediaID)
	entry.Media.Episodes = &episodeCount
	entry.Media.NextAiringEpisode = nil
}

func findCollectionEntryByMediaID(t *testing.T, collection *anilist.AnimeCollection, mediaID int) *anilist.AnimeListEntry {
	t.Helper()
	entry, found := collection.GetListEntryFromAnimeId(mediaID)
	require.True(t, found)
	return entry
}
