package anime_test

import (
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/releases/localfile"
	"testing"

	"github.com/stretchr/testify/require"
)

// #316: a media can come without its optional AniList fields (a hand-made request such as
// `media: {id: 21}`, a plugin, a custom source). Building its episodes dereferenced the missing
// format and panicked. A missing format now counts as "not a movie".
func TestNewEpisodeWithMediaOnlyID(t *testing.T) {
	mp := newCharMetadataProvider(t)
	media := &anilist.BaseAnime{ID: 21}
	m := charMetadata(charMedia(21, "Show"), 3)

	t.Run("not downloaded, from the AniDB episode", func(t *testing.T) {
		var ep *anime.Episode
		require.NotPanics(t, func() {
			ep = anime.NewEpisode(&anime.NewEpisodeOptions{
				AnimeMetadata:        m,
				Media:                media,
				MetadataWrapper:      mp.GetAnimeMetadataWrapper(media, m),
				OptionalAniDBEpisode: "2",
			})
		})
		require.False(t, ep.IsInvalid)
		require.Equal(t, "Episode 2", ep.DisplayTitle)
		require.Equal(t, "Episode title 2", ep.EpisodeTitle)
		require.Equal(t, 2, ep.EpisodeNumber)
	})

	t.Run("local file with metadata", func(t *testing.T) {
		lf := charFile(21, "/library/Show/Show - 03.mkv", 3, "3", localfile.LocalFileTypeMain)
		var ep *anime.Episode
		require.NotPanics(t, func() {
			ep = anime.NewEpisode(&anime.NewEpisodeOptions{
				LocalFile:       lf,
				AnimeMetadata:   m,
				Media:           media,
				MetadataWrapper: mp.GetAnimeMetadataWrapper(media, m),
				IsDownloaded:    true,
			})
		})
		require.Equal(t, "Episode 3", ep.DisplayTitle)
		require.Equal(t, "Episode title 3", ep.EpisodeTitle)
	})

	t.Run("local file without metadata", func(t *testing.T) {
		lf := charFile(21, "/library/Show/[Group] Show - 05 - Parsed Title [1080p].mkv", 5, "5", localfile.LocalFileTypeMain)
		var ep *anime.Episode
		require.NotPanics(t, func() {
			ep = anime.NewEpisode(&anime.NewEpisodeOptions{
				LocalFile:       lf,
				Media:           media,
				MetadataWrapper: mp.GetAnimeMetadataWrapper(media, nil),
				IsDownloaded:    true,
			})
		})
		require.Equal(t, "Episode 5", ep.DisplayTitle)
		require.Equal(t, lf.GetParsedEpisodeTitle(), ep.EpisodeTitle)
	})

	t.Run("simple episode", func(t *testing.T) {
		lf := charFile(21, "/library/Show/[Group] Show - 02 - Simple Title [1080p].mkv", 2, "2", localfile.LocalFileTypeMain)
		var ep *anime.Episode
		require.NotPanics(t, func() {
			ep = anime.NewSimpleEpisode(&anime.NewSimpleEpisodeOptions{
				LocalFile:       lf,
				Media:           media,
				IsDownloaded:    true,
				MetadataWrapper: mp.GetAnimeMetadataWrapper(media, nil),
			})
		})
		require.Equal(t, "Episode 2", ep.DisplayTitle)
		require.Equal(t, lf.GetParsedEpisodeTitle(), ep.EpisodeTitle)
	})
}

// #316: the episode list for downloading and streaming (also built for plugins, which pass their
// own media) dereferenced the media's status three times. A missing status now counts as
// "released, not finished": the episodes are listed, a batch isn't offered and the schedule
// isn't flagged as inaccurate.
func TestNewEntryDownloadInfoWithoutMediaStatus(t *testing.T) {
	mp := newCharMetadataProvider(t)
	media := charMedia(9316, "No Status", withEpisodes(3))
	media.Status = nil

	var info *anime.EntryDownloadInfo
	var err error
	require.NotPanics(t, func() {
		info, err = anime.NewEntryDownloadInfo(&anime.NewEntryDownloadInfoOptions{
			AnimeMetadata:       charMetadata(media, 3),
			Media:               media,
			MetadataProviderRef: mp.ref(),
		})
	})
	require.NoError(t, err)
	require.Equal(t, []int{1, 2, 3}, downloadEpisodeNumbers(info))
	require.False(t, info.CanBatch)
	require.False(t, info.BatchAll)
	require.False(t, info.HasInaccurateSchedule)
}
