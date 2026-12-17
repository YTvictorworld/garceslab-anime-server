package anime_test

import (
	"fmt"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/releases/localfile"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func downloadEpisodeNumbers(info *anime.EntryDownloadInfo) []int {
	ret := make([]int, 0)
	for _, ep := range info.EpisodesToDownload {
		ret = append(ret, ep.EpisodeNumber)
	}
	return ret
}

func downloadAniDBEpisodes(info *anime.EntryDownloadInfo) []string {
	ret := make([]string, 0)
	for _, ep := range info.EpisodesToDownload {
		ret = append(ret, ep.AniDBEpisode)
	}
	return ret
}

// NewEntryDownloadInfo lists the episodes still to download, after the progress and without the
// downloaded ones.
func TestCharNewEntryDownloadInfo(t *testing.T) {
	mp := newCharMetadataProvider(t)
	info := func(media *anilist.BaseAnime, mainEps int, specials []string, files []*localfile.LocalFile, progress *int, status *anilist.MediaListStatus) *anime.EntryDownloadInfo {
		t.Helper()
		ret, err := anime.NewEntryDownloadInfo(&anime.NewEntryDownloadInfoOptions{
			LocalFiles:          files,
			AnimeMetadata:       charMetadata(media, mainEps, specials...),
			Media:               media,
			Progress:            progress,
			Status:              status,
			MetadataProviderRef: mp.ref(),
		})
		require.NoError(t, err)
		return ret
	}
	current := anilist.MediaListStatusCurrent
	completed := anilist.MediaListStatusCompleted

	t.Run("finished show, nothing downloaded, no progress", func(t *testing.T) {
		media := charMedia(9201, "Finished", withEpisodes(5))
		got := info(media, 5, nil, nil, nil, nil)
		require.Equal(t, []int{1, 2, 3, 4, 5}, downloadEpisodeNumbers(got))
		require.True(t, got.CanBatch)
		require.True(t, got.BatchAll)
		require.False(t, got.Rewatch)
		require.False(t, got.HasInaccurateSchedule)
		require.Zero(t, got.AbsoluteOffset)
		for _, ep := range got.EpisodesToDownload {
			require.NotNil(t, ep.Episode)
			require.False(t, ep.Episode.IsDownloaded)
			require.Nil(t, ep.Episode.LocalFile)
			require.Equal(t, ep.AniDBEpisode, ep.Episode.AniDBEpisode)
		}
	})

	t.Run("progress and downloaded files", func(t *testing.T) {
		media := charMedia(9202, "Partial", withEpisodes(6))
		files := charMainFiles(media.ID, "Partial", 3, 5)
		got := info(media, 6, nil, files, new(2), &current)
		require.Equal(t, []int{4, 6}, downloadEpisodeNumbers(got))
		require.True(t, got.CanBatch)
		require.False(t, got.BatchAll, "files exist")
	})

	t.Run("completed means rewatch from the start", func(t *testing.T) {
		media := charMedia(9203, "Rewatch", withEpisodes(3))
		got := info(media, 3, nil, charMainFiles(media.ID, "Rewatch", 2), new(3), &completed)
		require.Equal(t, []int{1, 3}, downloadEpisodeNumbers(got))
		require.True(t, got.Rewatch)
		require.False(t, got.BatchAll)
	})

	t.Run("airing show stops before the next airing episode", func(t *testing.T) {
		media := charMedia(9204, "Airing", withStatus(anilist.MediaStatusReleasing), withNoEpisodeCount(), withNextAiring(4, 1_700_000_000, 3600))
		got := info(media, 12, nil, nil, new(0), &current)
		require.Equal(t, []int{1, 2, 3}, downloadEpisodeNumbers(got))
		require.False(t, got.CanBatch, "only finished shows can batch")
		require.False(t, got.HasInaccurateSchedule)
	})

	t.Run("airing show without a next episode has an inaccurate schedule", func(t *testing.T) {
		media := charMedia(9205, "Airing no schedule", withStatus(anilist.MediaStatusReleasing), withEpisodes(4))
		got := info(media, 4, nil, nil, nil, nil)
		require.True(t, got.HasInaccurateSchedule)
	})

	t.Run("not yet released returns an empty info", func(t *testing.T) {
		media := charMedia(9206, "Soon", withStatus(anilist.MediaStatusNotYetReleased))
		got := info(media, 12, nil, nil, nil, nil)
		require.Equal(t, &anime.EntryDownloadInfo{}, got)
	})

	t.Run("AniList counts episode 0", func(t *testing.T) {
		media := charMedia(9207, "Zero", withEpisodes(4))
		got := info(media, 3, []string{"S1"}, nil, nil, nil)
		require.Equal(t, []int{0, 1, 2, 3}, downloadEpisodeNumbers(got))
		require.Equal(t, []string{"S1", "1", "2", "3"}, downloadAniDBEpisodes(got))
		// Episode 0 maps to S1: a file with AniDB episode S1 counts as downloaded.
		files := []*localfile.LocalFile{charFile(media.ID, "/library/Zero/Zero - 00.mkv", 99, "S1", localfile.LocalFileTypeMain)}
		got = info(media, 3, []string{"S1"}, files, nil, nil)
		require.Equal(t, []int{1, 2, 3}, downloadEpisodeNumbers(got))
	})

	t.Run("AniList counts specials", func(t *testing.T) {
		media := charMedia(9208, "Specials", withEpisodes(5))
		got := info(media, 3, []string{"S1", "S2"}, nil, nil, nil)
		// Odd: the specials are added after the main episodes, numbered from the end down
		// (S1 is 5, S2 is 4).
		require.Equal(t, []int{1, 2, 3, 5, 4}, downloadEpisodeNumbers(got))
		require.Equal(t, []string{"1", "2", "3", "S1", "S2"}, downloadAniDBEpisodes(got))
	})

	t.Run("errors", func(t *testing.T) {
		media := charMedia(9209, "Errors", withNoEpisodeCount())
		_, err := anime.NewEntryDownloadInfo(&anime.NewEntryDownloadInfoOptions{Media: media, MetadataProviderRef: mp.ref()})
		require.EqualError(t, err, "could not get anime metadata")

		// Without an AniList count the metadata's count is used (none of these episodes aired,
		// so it is 0 here): no episodes, no error.
		got, err := anime.NewEntryDownloadInfo(&anime.NewEntryDownloadInfoOptions{Media: media, AnimeMetadata: charMetadata(media, 3), MetadataProviderRef: mp.ref()})
		require.NoError(t, err)
		require.Empty(t, got.EpisodesToDownload)
	})
}

// NewEpisodeCollection lists every episode of an anime (used by debrid streaming).
func TestCharNewEpisodeCollection(t *testing.T) {
	anime.ClearEpisodeCollectionCache()
	t.Cleanup(anime.ClearEpisodeCollectionCache)
	mp := newCharMetadataProvider(t)

	media := charMedia(9301, "Collection Show", withEpisodes(3))
	mp.set(media.ID, charMetadata(media, 3))
	ec, err := anime.NewEpisodeCollection(anime.NewEpisodeCollectionOptions{Media: media, MetadataProviderRef: mp.ref()})
	require.NoError(t, err)
	require.False(t, ec.HasMappingError)
	require.Equal(t, []int{1, 2, 3}, episodeNumbers(ec.Episodes))
	require.Equal(t, 1, mp.calls[media.ID])

	// Cached by media ID: the second call doesn't ask for metadata again.
	again, err := anime.NewEpisodeCollection(anime.NewEpisodeCollectionOptions{Media: media, MetadataProviderRef: mp.ref()})
	require.NoError(t, err)
	require.Same(t, ec, again)
	require.Equal(t, 1, mp.calls[media.ID])

	ep, ok := ec.FindEpisodeByNumber(2)
	require.True(t, ok)
	require.Equal(t, "2", ep.AniDBEpisode)
	_, ok = ec.FindEpisodeByNumber(9)
	require.False(t, ok)
	ep, ok = ec.FindEpisodeByAniDB("3")
	require.True(t, ok)
	require.Equal(t, 3, ep.EpisodeNumber)
	_, ok = ec.FindEpisodeByAniDB("S1")
	require.False(t, ok)

	// Episodes without a file count as main.
	mainEps, ok := ec.GetMainLocalFiles()
	require.True(t, ok)
	require.Len(t, mainEps, 3)
	next, ok := ec.FindNextEpisode(ec.Episodes[0])
	require.True(t, ok)
	require.Equal(t, 2, next.EpisodeNumber)
	_, ok = ec.FindNextEpisode(ec.Episodes[2])
	require.False(t, ok)

	// Without metadata a fallback with no episodes is used. The AniList count still lists every
	// episode ("Episode N", no episode title, no image), and HasMappingError stays false.
	noMeta := charMedia(9302, "No Metadata", withEpisodes(2))
	ec2, err := anime.NewEpisodeCollection(anime.NewEpisodeCollectionOptions{Media: noMeta, MetadataProviderRef: mp.ref()})
	require.NoError(t, err)
	require.False(t, ec2.HasMappingError)
	require.Equal(t, []int{1, 2}, episodeNumbers(ec2.Episodes))
	for _, ep := range ec2.Episodes {
		require.False(t, ep.IsInvalid)
		require.Equal(t, fmt.Sprintf("Episode %d", ep.EpisodeNumber), ep.DisplayTitle)
		require.Empty(t, ep.EpisodeTitle)
		require.Equal(t, strconv.Itoa(ep.EpisodeNumber), ep.AniDBEpisode)
		require.Zero(t, ep.AbsoluteEpisodeNumber)
		require.Empty(t, ep.EpisodeMetadata.Image)
		require.NotNil(t, ep.FileMetadata, "the placeholder file's metadata stays on the episode")
	}
	require.Equal(t, "No Metadata", ec2.Metadata.Titles["en"])

	// A media whose AniList count is 0. Odd: the download info then has a nil episode list, so
	// the "AniList only" branch runs (its comment says it should never happen): no episodes,
	// HasMappingError true, no error. The "no episodes found" error after it is never reached
	// this way.
	zero := charMedia(9305, "Zero Episodes", withEpisodes(0))
	ec3, err := anime.NewEpisodeCollection(anime.NewEpisodeCollectionOptions{Media: zero, MetadataProviderRef: mp.ref()})
	require.NoError(t, err)
	require.True(t, ec3.HasMappingError)
	require.Empty(t, ec3.Episodes)

	_, err = anime.NewEpisodeCollection(anime.NewEpisodeCollectionOptions{MetadataProviderRef: mp.ref()})
	require.Error(t, err)
}

// NewEpisodeCollectionFromLocalFiles lists the downloaded episodes of an anime.
func TestCharNewEpisodeCollectionFromLocalFiles(t *testing.T) {
	mp := newCharMetadataProvider(t)
	media := charMedia(9303, "Local Show", withEpisodes(3))
	mp.set(media.ID, charMetadata(media, 3))
	files := append(charMainFiles(media.ID, "Local Show", 2, 1), charMainFiles(9999, "Other", 1)...)

	ec, err := anime.NewEpisodeCollectionFromLocalFiles(t.Context(), anime.NewEpisodeCollectionFromLocalFilesOptions{
		LocalFiles:          files,
		Media:               media,
		AnimeCollection:     charCollection(charEntry{media: media, status: anilist.MediaListStatusCurrent}),
		PlatformRef:         newCharPlatform().ref(),
		MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)
	require.Equal(t, []int{1, 2}, episodeNumbers(ec.Episodes))
	require.True(t, ec.Episodes[0].IsDownloaded)
	require.Equal(t, 3, ec.Metadata.EpisodeCount)

	// Without metadata: the episodes of the simple entry and a fallback metadata with the titles.
	other := charMedia(9304, "No Meta Local", withEpisodes(2))
	ec, err = anime.NewEpisodeCollectionFromLocalFiles(t.Context(), anime.NewEpisodeCollectionFromLocalFilesOptions{
		LocalFiles:          charMainFiles(other.ID, "No Meta Local", 1),
		Media:               other,
		AnimeCollection:     charCollection(charEntry{media: other, status: anilist.MediaListStatusCurrent}),
		PlatformRef:         newCharPlatform().ref(),
		MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)
	require.Len(t, ec.Episodes, 1)
	require.Equal(t, "No Meta Local", ec.Metadata.Titles["en"])
	require.Empty(t, ec.Metadata.Episodes)
}
