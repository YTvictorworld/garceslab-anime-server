package anime_test

import (
	"runtime"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/releases/localfile"
	"testing"

	"github.com/stretchr/testify/require"
)

// The missing-episodes cache is kept per profile; setting nil removes it.
func TestCharMissingEpisodesCache(t *testing.T) {
	anime.ClearMissingEpisodesCache()
	t.Cleanup(anime.ClearMissingEpisodesCache)

	_, ok := anime.GetMissingEpisodesCache()
	require.False(t, ok)
	m := &anime.MissingEpisodes{}
	anime.SetMissingEpisodesCache(m)
	got, ok := anime.GetMissingEpisodesCacheFor(0)
	require.True(t, ok)
	require.Same(t, m, got)
	anime.SetMissingEpisodesCacheFor(3, m)
	anime.SetMissingEpisodesCacheFor(3, nil)
	_, ok = anime.GetMissingEpisodesCacheFor(3)
	require.False(t, ok)
	anime.ClearMissingEpisodesCache()
	_, ok = anime.GetMissingEpisodesCache()
	require.False(t, ok)
}

func playlistEpisode(mediaID int, number, progress int, aniDB string, withFile bool) *anime.PlaylistEpisode {
	ep := &anime.Episode{EpisodeNumber: number, ProgressNumber: progress, AniDBEpisode: aniDB, BaseAnime: &anilist.BaseAnime{ID: mediaID}}
	if withFile {
		ep.LocalFile = charFile(mediaID, "/library/P/P.mkv", number, aniDB, localfile.LocalFileTypeMain)
	}
	return &anime.PlaylistEpisode{Episode: ep, WatchType: anime.WatchTypeLocalFile}
}

// The playlist helpers find, step through and complete episodes.
func TestCharPlaylist(t *testing.T) {
	p := anime.NewPlaylist("My list")
	require.Equal(t, "My list", p.Name)
	require.NotNil(t, p.Episodes)
	require.Empty(t, p.Episodes)

	a1 := playlistEpisode(1, 1, 1, "1", true)
	a2 := playlistEpisode(1, 2, 2, "2", true)
	b1 := playlistEpisode(2, 1, 1, "1", false)
	b2 := playlistEpisode(2, 2, 2, "2", false)
	p.SetEpisodes([]*anime.PlaylistEpisode{a1, a2, b1, b2})

	got, ok := p.FindEpisode(2, 1)
	require.True(t, ok)
	require.Same(t, b1, got)
	_, ok = p.FindEpisode(3, 1)
	require.False(t, ok)

	next, ok := p.NextEpisode(a2)
	require.True(t, ok)
	require.Same(t, b1, next)
	_, ok = p.NextEpisode(b2)
	require.False(t, ok, "no episode after the last one")
	prev, ok := p.PreviousEpisode(b1)
	require.True(t, ok)
	require.Same(t, a2, prev)
	_, ok = p.PreviousEpisode(a1)
	require.False(t, ok)
	_, ok = p.NextEpisode(nil)
	require.False(t, ok)

	// With a local file on either side, episodes match by progress number; without, by AniDB
	// episode. A copy of a2 with another AniDB episode still matches a2.
	a2copy := playlistEpisode(1, 2, 2, "S9", true)
	next, ok = p.NextEpisode(a2copy)
	require.True(t, ok)
	require.Same(t, b1, next)
	b1copy := playlistEpisode(2, 9, 9, "1", false)
	next, ok = p.NextEpisode(b1copy)
	require.True(t, ok)
	require.Same(t, b2, next)

	// SetEpisodeCompleted matches by AniDB episode only, the first match.
	p.SetEpisodeCompleted(1, "2")
	require.True(t, a2.IsCompleted)
	p.SetEpisodeCompleted(9, "1")
	toWatch := p.GetEpisodesToWatch()
	require.Equal(t, []*anime.PlaylistEpisode{a1, b1, b2}, toWatch)
}

// The legacy playlist of local files.
func TestCharLegacyPlaylist(t *testing.T) {
	p := anime.NewLegacyPlaylist("Old")
	require.Equal(t, "Old", p.Name)
	require.Empty(t, p.LocalFiles)

	f1 := charFile(1, "/library/A/One.mkv", 1, "1", localfile.LocalFileTypeMain)
	f2 := charFile(1, "/library/A/Two.mkv", 2, "2", localfile.LocalFileTypeMain)
	p.SetLocalFiles([]*localfile.LocalFile{f1})
	p.AddLocalFile(f2)
	require.Equal(t, []*localfile.LocalFile{f1, f2}, p.LocalFiles)

	// Paths are compared with util.NormalizePath: as they are on Linux, lower case with forward
	// slashes on Windows.
	require.True(t, p.LocalFileExists("/library/A/One.mkv", p.LocalFiles))
	if runtime.GOOS != "windows" {
		require.False(t, p.LocalFileExists("/LIBRARY/A/ONE.MKV", p.LocalFiles))
	}
	// Odd: LocalFileExists looks in the list it is given, not in the playlist.
	require.False(t, p.LocalFileExists("/library/A/One.mkv", nil))

	p.RemoveLocalFile("/library/A/One.mkv")
	require.Equal(t, []*localfile.LocalFile{f2}, p.LocalFiles)
	p.RemoveLocalFile("/not/there.mkv")
	require.Len(t, p.LocalFiles, 1)
}

// NewAnimeMetadataFromEntry builds metadata from an entry's episodes. Nothing calls it today.
func TestCharNewAnimeMetadataFromEntry(t *testing.T) {
	media := charMedia(9805, "From Entry")
	eps := []*anime.Episode{
		{EpisodeNumber: 1, DisplayTitle: "Episode 1", FileMetadata: &localfile.LocalFileMetadata{AniDBEpisode: "1"}, EpisodeMetadata: &anime.EpisodeMetadata{Image: "https://img.invalid/1.jpg"}},
		{EpisodeNumber: 2, DisplayTitle: "Episode 2", FileMetadata: &localfile.LocalFileMetadata{AniDBEpisode: "2"}, EpisodeMetadata: &anime.EpisodeMetadata{}},
	}
	m := anime.NewAnimeMetadataFromEntry(media, eps)
	require.Equal(t, 2, m.EpisodeCount)
	require.Equal(t, "From Entry", m.Titles["en"])
	require.Equal(t, "From Entry (romaji)", m.Titles["x-jat"])
	require.Equal(t, media.ID, m.Mappings.AnilistId)
	require.Equal(t, "Episode 1", m.Episodes["1"].Title)
	require.Equal(t, "https://img.invalid/1.jpg", m.Episodes["1"].Image)
	require.True(t, m.Episodes["2"].HasImage, "always true, even without an image")
}
