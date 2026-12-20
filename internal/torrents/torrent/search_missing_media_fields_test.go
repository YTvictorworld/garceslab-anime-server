package torrent

import (
	"context"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/testmocks"
	"testing"

	"github.com/stretchr/testify/require"
)

// #316: a search whose media has only an id (no format, status, title...: a hand-made request
// such as `media: {id: 21}`) built every preview's episode by dereferencing the missing format.
// The panic was recovered per preview, so the search answered with torrents but no previews.
// A missing format now counts as "not a movie".
func TestSearchAnimePreviewsWithMediaOnlyID(t *testing.T) {
	metadataCache.Clear()
	provider := newStubAnimeProvider(hibiketorrent.AnimeProviderSettings{
		Type:           hibiketorrent.AnimeProviderTypeMain,
		CanSmartSearch: true,
	})
	provider.smartResults = []*hibiketorrent.AnimeTorrent{{
		Name: "[Group] Example Show - 01 (1080p).mkv", InfoHash: "hash-316", EpisodeNumber: 1,
	}}
	animeMetadata := &metadata.AnimeMetadata{
		Titles: map[string]string{},
		Episodes: map[string]*metadata.EpisodeMetadata{
			"1": {Episode: "1", EpisodeNumber: 1, Title: "The first one"},
		},
		EpisodeCount: 1,
	}
	metadataProvider := testmocks.NewFakeMetadataProviderBuilder().WithAnimeMetadata(21, animeMetadata).Build()
	repo := newTorrentRepositoryForTests(map[string]*stubAnimeProvider{"main": provider}, metadataProvider)
	repo.SetSettings(&RepositorySettings{DefaultAnimeProvider: "main"})

	result, err := repo.SearchAnimeFresh(context.Background(), AnimeSearchOptions{
		Type:          AnimeSearchTypeSmart,
		Media:         &anilist.BaseAnime{ID: 21},
		EpisodeNumber: 1,
	})
	require.NoError(t, err)
	require.Len(t, result.Torrents, 1)
	require.Len(t, result.Previews, 1, "the preview was dropped by a recovered panic")
	ep := result.Previews[0].Episode
	require.NotNil(t, ep)
	require.Equal(t, "Episode 1", ep.DisplayTitle, "a media without a format is not a movie")
	require.Equal(t, "The first one", ep.EpisodeTitle)
	require.Equal(t, 1, ep.EpisodeNumber)
}
