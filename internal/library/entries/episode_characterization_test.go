package anime_test

import (
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	"seanime/internal/releases/localfile"
	"testing"

	"github.com/stretchr/testify/require"
)

// NewEpisode from a local file, with and without AniDB metadata, for each file type.
func TestCharNewEpisodeFromLocalFile(t *testing.T) {
	mp := newCharMetadataProvider(t)
	show := charMedia(9001, "Show")
	movie := charMedia(9002, "Film", withFormat(anilist.MediaFormatMovie), withEpisodes(1), withUserPreferred("Film Preferred"))
	showMeta := charMetadata(show, 12, "S1")
	showMeta.Episodes["OP1"] = &metadata.EpisodeMetadata{Title: "Opening 1", Episode: "OP1"}
	movieMeta := charMetadata(movie, 1)

	newEp := func(media *anilist.BaseAnime, m *metadata.AnimeMetadata, lf *localfile.LocalFile, offset int) *anime.Episode {
		return anime.NewEpisode(&anime.NewEpisodeOptions{
			LocalFile:       lf,
			AnimeMetadata:   m,
			Media:           media,
			MetadataWrapper: mp.GetAnimeMetadataWrapper(media, m),
			ProgressOffset:  offset,
			IsDownloaded:    true,
		})
	}

	t.Run("main episode with metadata", func(t *testing.T) {
		lf := charFile(show.ID, "/library/Show/[Group] Show - 03 - The Title [1080p].mkv", 3, "3", localfile.LocalFileTypeMain)
		ep := newEp(show, showMeta, lf, 0)
		require.Equal(t, localfile.LocalFileTypeMain, ep.Type)
		require.Equal(t, "Episode 3", ep.DisplayTitle)
		require.Equal(t, "Episode title 3", ep.EpisodeTitle)
		require.Equal(t, 3, ep.EpisodeNumber)
		require.Equal(t, 3, ep.ProgressNumber)
		require.Equal(t, "3", ep.AniDBEpisode)
		require.Equal(t, 3, ep.AbsoluteEpisodeNumber)
		require.True(t, ep.IsDownloaded)
		require.False(t, ep.IsInvalid)
		require.Empty(t, ep.MetadataIssue)
		require.Same(t, lf, ep.LocalFile)
		require.Same(t, lf.Metadata, ep.FileMetadata)
		require.Same(t, show, ep.BaseAnime)
		require.NotNil(t, ep.EpisodeMetadata)
		require.Equal(t, "Episode title 3", ep.EpisodeMetadata.Title)
		require.False(t, ep.EpisodeMetadata.IsFiller)
	})

	t.Run("main episode with a progress offset", func(t *testing.T) {
		lf := charFile(show.ID, "/library/Show/Show - 03.mkv", 3, "3", localfile.LocalFileTypeMain)
		ep := newEp(show, showMeta, lf, 1)
		require.Equal(t, 3, ep.EpisodeNumber)
		require.Equal(t, 4, ep.ProgressNumber)
	})

	t.Run("main episode without metadata uses the parsed episode title", func(t *testing.T) {
		lf := charFile(show.ID, "/library/Show/[Group] Show - 05 - Parsed Title [1080p].mkv", 5, "5", localfile.LocalFileTypeMain)
		ep := newEp(show, nil, lf, 0)
		require.Equal(t, "Episode 5", ep.DisplayTitle)
		require.Equal(t, lf.GetParsedEpisodeTitle(), ep.EpisodeTitle)
		// Without metadata the AniDB episode and the absolute number stay empty.
		require.Empty(t, ep.AniDBEpisode)
		require.Zero(t, ep.AbsoluteEpisodeNumber)
		require.False(t, ep.IsInvalid)
	})

	t.Run("main episode not in the metadata", func(t *testing.T) {
		lf := charFile(show.ID, "/library/Show/Show - 40.mkv", 40, "40", localfile.LocalFileTypeMain)
		ep := newEp(show, showMeta, lf, 0)
		require.Equal(t, "Episode 40", ep.DisplayTitle)
		require.Empty(t, ep.AniDBEpisode)
		require.False(t, ep.IsInvalid)
	})

	t.Run("movie", func(t *testing.T) {
		lf := charFile(movie.ID, "/library/Film/Film (2020).mkv", 1, "1", localfile.LocalFileTypeMain)
		ep := newEp(movie, movieMeta, lf, 0)
		require.Equal(t, "Film Preferred", ep.DisplayTitle)
		require.Equal(t, "Complete Movie", ep.EpisodeTitle)
		ep = newEp(movie, nil, lf, 0)
		require.Equal(t, "Film Preferred", ep.DisplayTitle)
		require.Equal(t, "Complete Movie", ep.EpisodeTitle)
	})

	t.Run("special with metadata", func(t *testing.T) {
		lf := charFile(show.ID, "/library/Show/Show - S01.mkv", 1, "S1", localfile.LocalFileTypeSpecial)
		ep := newEp(show, showMeta, lf, 0)
		require.Equal(t, localfile.LocalFileTypeSpecial, ep.Type)
		require.Equal(t, "Special 1", ep.DisplayTitle)
		require.Equal(t, "Special title S1", ep.EpisodeTitle)
		require.Equal(t, "S1", ep.AniDBEpisode)
		require.Equal(t, 1, ep.EpisodeNumber)
		require.Zero(t, ep.ProgressNumber)
	})

	t.Run("special without metadata", func(t *testing.T) {
		lf := charFile(show.ID, "/library/Show/Show - S02.mkv", 2, "S2", localfile.LocalFileTypeSpecial)
		ep := newEp(show, showMeta, lf, 0)
		require.Equal(t, "Special 2", ep.DisplayTitle)
		require.Empty(t, ep.AniDBEpisode)
		require.Zero(t, ep.ProgressNumber)
	})

	t.Run("NC with metadata", func(t *testing.T) {
		lf := charFile(show.ID, "/library/Show/Show - NCOP1.mkv", 0, "OP1", localfile.LocalFileTypeNC)
		ep := newEp(show, showMeta, lf, 0)
		require.Equal(t, localfile.LocalFileTypeNC, ep.Type)
		require.Equal(t, "Opening 1", ep.DisplayTitle)
		// The episode title comes back from the episode metadata when it is empty.
		require.Equal(t, "Opening 1", ep.EpisodeTitle)
		require.Zero(t, ep.EpisodeNumber)
		require.Zero(t, ep.ProgressNumber)
	})

	t.Run("NC without metadata uses the parsed title", func(t *testing.T) {
		lf := charFile(show.ID, "/library/Show/Show - NCED.mkv", 0, "ED9", localfile.LocalFileTypeNC)
		ep := newEp(show, showMeta, lf, 0)
		require.Equal(t, lf.GetParsedTitle(), ep.DisplayTitle)
	})

	t.Run("forced remapping when the progress offset is -1", func(t *testing.T) {
		// The hydrator set "S1" for an episode 0; NewEpisode remaps S1 to 1 and shifts the others.
		ep0 := newEp(show, showMeta, charFile(show.ID, "/library/Show/Show - 00.mkv", 0, "S1", localfile.LocalFileTypeMain), -1)
		require.Equal(t, "forced_remapping", ep0.MetadataIssue)
		require.Equal(t, "1", ep0.AniDBEpisode)
		require.Equal(t, 0, ep0.EpisodeNumber)
		require.Equal(t, 0, ep0.ProgressNumber)

		ep3 := newEp(show, showMeta, charFile(show.ID, "/library/Show/Show - 03.mkv", 3, "3", localfile.LocalFileTypeMain), -1)
		require.Equal(t, "forced_remapping", ep3.MetadataIssue)
		require.Equal(t, "2", ep3.AniDBEpisode, "OffsetAnidbEpisode with offset -1 lowers the AniDB episode")
		// Odd: the progress offset stays -1 for the other files, so the progress number is episode - 1.
		require.Equal(t, 2, ep3.ProgressNumber)
	})

	t.Run("unknown file type is invalid", func(t *testing.T) {
		lf := charFile(show.ID, "/library/Show/Show - 07.mkv", 7, "7", localfile.LocalFileType("other"))
		ep := newEp(show, showMeta, lf, 0)
		require.True(t, ep.IsInvalid)
		require.Equal(t, lf.GetParsedTitle(), ep.DisplayTitle)
		require.Empty(t, ep.EpisodeTitle)
	})
}

// NewEpisode without a local file lists an episode that isn't downloaded, from its AniDB number.
func TestCharNewEpisodeFromAniDBEpisode(t *testing.T) {
	mp := newCharMetadataProvider(t)
	show := charMedia(9003, "Show")
	m := charMetadata(show, 12, "S1")
	m.Episodes["OP1"] = &metadata.EpisodeMetadata{Title: "Opening 1", Episode: "OP1"}

	newEp := func(aniDB string, offset int) *anime.Episode {
		return anime.NewEpisode(&anime.NewEpisodeOptions{
			AnimeMetadata:        m,
			Media:                show,
			MetadataWrapper:      mp.GetAnimeMetadataWrapper(show, m),
			OptionalAniDBEpisode: aniDB,
			ProgressOffset:       offset,
		})
	}

	ep := newEp("4", 0)
	require.False(t, ep.IsDownloaded)
	require.Nil(t, ep.LocalFile)
	require.Equal(t, localfile.LocalFileTypeMain, ep.Type)
	require.Equal(t, "Episode 4", ep.DisplayTitle)
	require.Equal(t, "Episode title 4", ep.EpisodeTitle)
	require.Equal(t, 4, ep.EpisodeNumber)
	require.Equal(t, 4, ep.ProgressNumber)
	require.Equal(t, "4", ep.AniDBEpisode)

	ep = newEp("4", 1)
	require.Equal(t, 5, ep.ProgressNumber)

	ep = newEp("S1", 0)
	require.Equal(t, localfile.LocalFileTypeSpecial, ep.Type)
	require.Equal(t, "Special 1", ep.DisplayTitle)
	// Odd: a special that isn't downloaded gets a progress number (episode + offset), a
	// downloaded one gets 0.
	require.Equal(t, 1, ep.ProgressNumber)

	ep = newEp("OP1", 0)
	require.Equal(t, localfile.LocalFileTypeNC, ep.Type)
	require.Equal(t, "OP1", ep.DisplayTitle)

	// Not in the metadata: an empty, invalid episode.
	ep = newEp("99", 0)
	require.True(t, ep.IsInvalid)
	require.Empty(t, ep.DisplayTitle)
	require.Nil(t, ep.EpisodeMetadata)

	// No metadata at all: invalid too.
	ep = anime.NewEpisode(&anime.NewEpisodeOptions{Media: show, OptionalAniDBEpisode: "1", MetadataWrapper: mp.GetAnimeMetadataWrapper(show, nil)})
	require.True(t, ep.IsInvalid)
}

// NewSimpleEpisode lists a local file without AniDB metadata.
func TestCharNewSimpleEpisode(t *testing.T) {
	mp := newCharMetadataProvider(t)
	show := charMedia(9004, "Show")
	movie := charMedia(9005, "Film", withFormat(anilist.MediaFormatMovie), withUserPreferred("Film Preferred"))
	wrapper := mp.GetAnimeMetadataWrapper(show, nil)

	lf := charFile(show.ID, "/library/Show/[Group] Show - 02 - Simple Title [1080p].mkv", 2, "2", localfile.LocalFileTypeMain)
	ep := anime.NewSimpleEpisode(&anime.NewSimpleEpisodeOptions{LocalFile: lf, Media: show, IsDownloaded: true, MetadataWrapper: wrapper})
	require.Equal(t, "Episode 2", ep.DisplayTitle)
	require.Equal(t, lf.GetParsedEpisodeTitle(), ep.EpisodeTitle)
	require.Equal(t, 2, ep.EpisodeNumber)
	require.Equal(t, 2, ep.ProgressNumber)
	require.Equal(t, "no_anidb_data", ep.MetadataIssue, "every simple episode is marked as having no AniDB data")
	require.False(t, ep.IsInvalid)
	// The image comes from the metadata wrapper (the banner without metadata); the cover image
	// set first is overwritten.
	require.Equal(t, show.GetBannerImageSafe(), ep.EpisodeMetadata.Image)

	special := anime.NewSimpleEpisode(&anime.NewSimpleEpisodeOptions{LocalFile: charFile(show.ID, "/library/Show/Show - S01.mkv", 1, "S1", localfile.LocalFileTypeSpecial), Media: show, MetadataWrapper: wrapper})
	require.Equal(t, "Special 1", special.DisplayTitle)
	require.Zero(t, special.ProgressNumber)

	nc := anime.NewSimpleEpisode(&anime.NewSimpleEpisodeOptions{LocalFile: charFile(show.ID, "/library/Show/Show - NCOP.mkv", 0, "OP1", localfile.LocalFileTypeNC), Media: show, MetadataWrapper: wrapper})
	require.Zero(t, nc.EpisodeNumber)
	require.NotEmpty(t, nc.DisplayTitle)

	film := anime.NewSimpleEpisode(&anime.NewSimpleEpisodeOptions{LocalFile: charFile(movie.ID, "/library/Film/Film.mkv", 1, "1", localfile.LocalFileTypeMain), Media: movie, MetadataWrapper: mp.GetAnimeMetadataWrapper(movie, nil)})
	require.Equal(t, "Film Preferred", film.DisplayTitle)
	require.Equal(t, "Complete Movie", film.EpisodeTitle)

	noFile := anime.NewSimpleEpisode(&anime.NewSimpleEpisodeOptions{Media: show, MetadataWrapper: wrapper})
	require.True(t, noFile.IsInvalid)
	require.Equal(t, "no_anidb_data", noFile.MetadataIssue)
}

// The nil-safe Episode getters.
func TestCharEpisodeHelpers(t *testing.T) {
	var nilEp *anime.Episode
	require.Equal(t, -1, nilEp.GetEpisodeNumber())
	require.Equal(t, -1, nilEp.GetProgressNumber())
	require.False(t, nilEp.IsMain())
	require.Nil(t, nilEp.GetLocalFile())

	lf := charFile(1, "/library/A/A - 01.mkv", 1, "1", localfile.LocalFileTypeMain)
	ep := &anime.Episode{EpisodeNumber: 1, ProgressNumber: 2, LocalFile: lf}
	require.Equal(t, 1, ep.GetEpisodeNumber())
	require.Equal(t, 2, ep.GetProgressNumber())
	require.True(t, ep.IsMain())
	require.Same(t, lf, ep.GetLocalFile())
	require.False(t, (&anime.Episode{}).IsMain(), "an episode without a file is never main")
}

// NewEpisodeMetadata copies what the wrapper returns and never marks fillers.
func TestCharNewEpisodeMetadata(t *testing.T) {
	mp := newCharMetadataProvider(t)
	show := charMedia(9006, "Show")
	m := charMetadata(show, 3)
	m.Episodes["2"].Image = "https://img.invalid/ep2.jpg"
	m.Episodes["2"].Length = 24
	m.Episodes["2"].AirDate = "2020-01-08"
	wrapper := mp.GetAnimeMetadataWrapper(show, m)

	md := anime.NewEpisodeMetadata(wrapper, m.Episodes["2"], "ignored", show)
	require.Equal(t, "https://img.invalid/ep2.jpg", md.Image)
	require.Equal(t, 24, md.Length)
	require.Equal(t, "2020-01-08", md.AirDate)
	require.Equal(t, "Episode title 2", md.Title)
	require.False(t, md.IsFiller)

	// Without an AniDB episode the given episode string is used; the wrapper falls back to the banner.
	md = anime.NewEpisodeMetadata(mp.GetAnimeMetadataWrapper(show, nil), nil, "7", show)
	require.Equal(t, show.GetBannerImageSafe(), md.Image)
	require.Equal(t, "Seventh episode of Show.", md.Overview)
}
