package torrentstream

import (
	"seanime/internal/catalog/metadata_provider"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/testmocks"
	"seanime/internal/util"
	"testing"

	"github.com/stretchr/testify/require"
)

// #316: an anime being watched whose media has no status (a custom source, a plugin) was skipped
// by the "next episode" pass but dereferenced by the "anime" pass, so the panic (recovered)
// dropped the whole streaming section of the library. It is now skipped by both, as before for
// the first one.
func TestHydrateStreamCollectionSkipsMediaWithoutStatus(t *testing.T) {
	media := testmocks.NewBaseAnimeBuilder(31601, "Normal Show").WithEpisodes(12).Build()
	noStatus := testmocks.NewBaseAnimeBuilder(31602, "No Status Show").WithEpisodes(12).Build()
	noStatus.Status = nil

	fakeMetadata := testmocks.NewFakeMetadataProviderBuilder().
		WithAnimeMetadata(media.ID, anime.NewAnimeMetadataFromEpisodeCount(media, []int{1, 2, 3})).
		Build()
	repo, _, _ := newTorrentstreamTestRepositoryWithMetadataProvider(t, fakeMetadata)
	libraryCollection := &anime.LibraryCollection{}

	repo.HydrateStreamCollection(&HydrateStreamCollectionOptions{
		AnimeCollection: &anilist.AnimeCollection{
			MediaListCollection: &anilist.AnimeCollection_MediaListCollection{
				Lists: []*anilist.AnimeCollection_MediaListCollection_Lists{
					newAnimeCollectionList(anilist.MediaListStatusCurrent,
						newAnimeCollectionEntry(media, 1, anilist.MediaListStatusCurrent),
						newAnimeCollectionEntry(noStatus, 1, anilist.MediaListStatusCurrent),
					),
				},
			},
		},
		LibraryCollection:   libraryCollection,
		MetadataProviderRef: util.NewRef[metadata_provider.Provider](fakeMetadata),
	})

	require.NotNil(t, libraryCollection.Stream, "the streaming section was dropped by a recovered panic")
	require.Len(t, libraryCollection.Stream.ContinueWatchingList, 1)
	require.Equal(t, media.ID, libraryCollection.Stream.ContinueWatchingList[0].BaseAnime.ID)
	require.Len(t, libraryCollection.Stream.Anime, 1)
	require.Equal(t, media.ID, libraryCollection.Stream.Anime[0].ID)
	require.NotContains(t, libraryCollection.Stream.ListData, noStatus.ID)
}
