package shared_platform

import (
	"context"
	"testing"

	"seanime/internal/modules/catalog/contracts/anilist"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#181): the cache layer returned a collection and kept reading it in a
// background goroutine (to remember which media are in the collection), while the caller, the
// AniList platform, was already changing it (merging custom sources, removing custom lists and
// novels). `go test -race` reported it on every collection refresh. The media ids are now read
// before the collection is returned, so the caller can change it right away.
func TestCacheLayerCollectionTrackingIsDoneBeforeReturning(t *testing.T) {
	ctx := context.Background()
	client := &cacheLayerTestClient{
		cacheDir:        t.TempDir(),
		animeCollection: newTestAnimeCollection(101, 1, anilist.MediaListStatusCurrent, 1),
		mangaCollection: newTestMangaCollection(202, 2, anilist.MediaListStatusCurrent, 1),
		relations: &anilist.AnimeCollectionWithRelations{MediaListCollection: &anilist.AnimeCollectionWithRelations_MediaListCollection{
			Lists: []*anilist.AnimeCollectionWithRelations_MediaListCollection_Lists{{
				Entries: []*anilist.AnimeCollectionWithRelations_MediaListCollection_Lists_Entries{{Media: &anilist.CompleteAnime{ID: 303}}},
			}},
		}},
	}
	cacheLayer := newTestCacheLayer(t, client)

	anime, err := cacheLayer.AnimeCollection(ctx, new("user"))
	require.NoError(t, err)
	_, tracked := cacheLayer.collectionMediaIDs.Get(101)
	require.True(t, tracked, "anime collection tracked before returning")
	// The caller changes the collection at once, as the platform does.
	anime.MediaListCollection.Lists[0].Entries = nil
	anime.MediaListCollection.Lists = anime.MediaListCollection.Lists[:1]

	manga, err := cacheLayer.MangaCollection(ctx, new("user"))
	require.NoError(t, err)
	_, tracked = cacheLayer.collectionMediaIDs.Get(202)
	require.True(t, tracked, "manga collection tracked before returning")
	manga.MediaListCollection.Lists[0].Entries = nil
	manga.MediaListCollection.Lists = manga.MediaListCollection.Lists[:1]

	relations, err := cacheLayer.AnimeCollectionWithRelations(ctx, new("user"))
	require.NoError(t, err)
	_, tracked = cacheLayer.collectionMediaIDs.Get(303)
	require.True(t, tracked, "collection with relations tracked before returning")
	relations.MediaListCollection.Lists[0].Entries = nil
	relations.MediaListCollection.Lists = nil

	cacheLayer.Close() // wait for any background work before the race detector's verdict
}
