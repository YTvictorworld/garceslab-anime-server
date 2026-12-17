package anime_test

import (
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	"seanime/internal/releases/localfile"
	"testing"

	"github.com/stretchr/testify/require"
)

// NewEntry for an anime in the AniList collection, with metadata and local files.
func TestCharNewEntryInCollection(t *testing.T) {
	mp := newCharMetadataProvider(t)
	show := charMedia(9101, "Entry Show")
	other := charMedia(9102, "Other Show")
	collection := charCollection(
		charEntry{media: show, status: anilist.MediaListStatusCurrent, progress: 2, score: 80, repeat: 1},
		charEntry{media: other, status: anilist.MediaListStatusPlanning},
	)
	m := charMetadata(show, 12)
	m.Mappings.AnidbId = 4242
	mp.set(show.ID, m)
	plat := newCharPlatform()

	files := append(charMainFiles(show.ID, "Entry Show", 3, 1, 2), charMainFiles(other.ID, "Other Show", 1)...)
	files = append(files, charFile(show.ID, "/library/Entry Show/Entry Show - S01.mkv", 1, "S1", localfile.LocalFileTypeSpecial))

	entry, err := anime.NewEntry(t.Context(), &anime.NewEntryOptions{
		MediaId:             show.ID,
		LocalFiles:          files,
		AnimeCollection:     collection,
		PlatformRef:         plat.ref(),
		MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)
	require.Empty(t, plat.calls, "an anime in the collection is not fetched")

	require.Equal(t, show.ID, entry.MediaId)
	require.Same(t, show, entry.Media)
	require.Equal(t, 12, entry.CurrentEpisodeCount)
	require.Equal(t, 4242, entry.AnidbId)
	require.Len(t, entry.LocalFiles, 4, "only this anime's files")

	require.NotNil(t, entry.EntryListData)
	require.Equal(t, 2, entry.EntryListData.Progress)
	require.Equal(t, 80.0, entry.EntryListData.Score)
	require.Equal(t, 1, entry.EntryListData.Repeat)
	require.Equal(t, anilist.MediaListStatusCurrent, *entry.EntryListData.Status)
	require.True(t, entry.IsInAnimeCollection())

	require.NotNil(t, entry.EntryLibraryData)
	require.Equal(t, "/library/Entry Show", entry.EntryLibraryData.SharedPath)
	require.Equal(t, 3, entry.EntryLibraryData.MainFileCount)
	require.Equal(t, 1, entry.EntryLibraryData.UnwatchedCount, "episode 3 is the only main file after progress 2")
	require.False(t, entry.EntryLibraryData.AllFilesLocked)

	// Episodes come from the local files, sorted by episode number (the special, number 1, keeps
	// its place next to episode 1).
	require.Len(t, entry.Episodes, 4)
	require.Equal(t, []int{1, 1, 2, 3}, episodeNumbers(entry.Episodes))

	require.NotNil(t, entry.NextEpisode)
	require.Equal(t, 3, entry.NextEpisode.EpisodeNumber)

	require.NotNil(t, entry.EntryDownloadInfo)
	require.Len(t, entry.EntryDownloadInfo.EpisodesToDownload, 9, "episodes 4 to 12")
	require.True(t, entry.IsDownloaded())
	require.False(t, entry.HasWatchedAll())
	require.Equal(t, 2, entry.GetCurrentProgress())
}

// NewEntry for an anime that isn't in the collection fetches it from the platform.
func TestCharNewEntryNotInCollection(t *testing.T) {
	mp := newCharMetadataProvider(t)
	show := charMedia(9103, "Fetched Show", withEpisodes(3))
	mp.set(show.ID, charMetadata(show, 3))
	plat := newCharPlatform(show)

	entry, err := anime.NewEntry(t.Context(), &anime.NewEntryOptions{
		MediaId:             show.ID,
		LocalFiles:          charMainFiles(show.ID, "Fetched Show", 1),
		AnimeCollection:     charCollection(),
		PlatformRef:         plat.ref(),
		MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)
	require.Equal(t, []int{show.ID}, plat.calls)
	require.Same(t, show, entry.Media)
	require.Nil(t, entry.EntryListData, "no list data outside the collection")
	require.False(t, entry.IsInAnimeCollection())
	require.Zero(t, entry.GetCurrentProgress())
	require.Len(t, entry.Episodes, 1)
	require.NotNil(t, entry.NextEpisode, "progress 0: the next episode is episode 1")
	require.Equal(t, 1, entry.NextEpisode.EpisodeNumber)

	// The platform error comes back as is.
	_, err = anime.NewEntry(t.Context(), &anime.NewEntryOptions{
		MediaId:             424242,
		AnimeCollection:     charCollection(),
		PlatformRef:         plat.ref(),
		MetadataProviderRef: mp.ref(),
	})
	require.ErrorContains(t, err, "no media 424242")
}

// Without metadata, NewEntry builds the entry like NewSimpleEntry and adds download info made
// from the AniList episode count.
func TestCharNewEntryWithoutMetadata(t *testing.T) {
	mp := newCharMetadataProvider(t)
	show := charMedia(9104, "No Metadata Show", withEpisodes(4))
	collection := charCollection(charEntry{media: show, status: anilist.MediaListStatusCurrent, progress: 1})

	entry, err := anime.NewEntry(t.Context(), &anime.NewEntryOptions{
		MediaId:             show.ID,
		LocalFiles:          charMainFiles(show.ID, "No Metadata Show", 1, 2),
		AnimeCollection:     collection,
		PlatformRef:         newCharPlatform().ref(),
		MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)
	require.Zero(t, entry.AnidbId)
	require.Len(t, entry.Episodes, 2)
	for _, ep := range entry.Episodes {
		require.Equal(t, "no_anidb_data", ep.MetadataIssue)
	}
	require.NotNil(t, entry.NextEpisode)
	require.Equal(t, 2, entry.NextEpisode.EpisodeNumber)
	require.NotNil(t, entry.EntryListData)
	require.Equal(t, 1, entry.EntryListData.Progress)
	require.NotNil(t, entry.EntryDownloadInfo)
	var toDownload []int
	for _, ep := range entry.EntryDownloadInfo.EpisodesToDownload {
		toDownload = append(toDownload, ep.EpisodeNumber)
	}
	require.Equal(t, []int{3, 4}, toDownload)
}

// NewEntry needs a collection and a platform.
func TestCharNewEntryMissingArguments(t *testing.T) {
	mp := newCharMetadataProvider(t)
	_, err := anime.NewEntry(t.Context(), &anime.NewEntryOptions{MediaId: 1, PlatformRef: newCharPlatform().ref(), MetadataProviderRef: mp.ref()})
	require.EqualError(t, err, "missing arguments when creating media entry")

	_, err = anime.NewSimpleEntry(t.Context(), &anime.NewSimpleAnimeEntryOptions{MediaId: 1, PlatformRef: newCharPlatform().ref(), MetadataProviderRef: mp.ref()})
	require.EqualError(t, err, "missing arguments when creating simple media entry")
}

// When AniList counts an episode 0 that AniDB lists as S1, files with an episode 0 shift the
// progress numbers by one.
func TestCharNewEntryEpisodeZeroDiscrepancy(t *testing.T) {
	mp := newCharMetadataProvider(t)
	show := charMedia(9105, "Zero Show", withEpisodes(13))
	m := charMetadata(show, 12, "S1")
	mp.set(show.ID, m)
	require.Equal(t, anime.DiscrepancyAniListCountsEpisodeZero, anime.FindDiscrepancy(show, m))
	collection := charCollection(charEntry{media: show, status: anilist.MediaListStatusCurrent, progress: 1})

	files := []*localfile.LocalFile{
		charFile(show.ID, "/library/Zero Show/Zero Show - 00.mkv", 0, "S1", localfile.LocalFileTypeMain),
		charFile(show.ID, "/library/Zero Show/Zero Show - 01.mkv", 1, "1", localfile.LocalFileTypeMain),
	}
	entry, err := anime.NewEntry(t.Context(), &anime.NewEntryOptions{
		MediaId: show.ID, LocalFiles: files, AnimeCollection: collection,
		PlatformRef: newCharPlatform().ref(), MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)
	require.Len(t, entry.Episodes, 2)
	require.Equal(t, 0, entry.Episodes[0].EpisodeNumber)
	require.Equal(t, 1, entry.Episodes[0].ProgressNumber)
	require.Equal(t, 1, entry.Episodes[1].EpisodeNumber)
	require.Equal(t, 2, entry.Episodes[1].ProgressNumber)
	require.NotNil(t, entry.NextEpisode)
	require.Equal(t, 1, entry.NextEpisode.EpisodeNumber, "progress 1 means episode 0 was watched")

	// Without a file for episode 0 there is no offset.
	entry, err = anime.NewEntry(t.Context(), &anime.NewEntryOptions{
		MediaId: show.ID, LocalFiles: files[1:], AnimeCollection: collection,
		PlatformRef: newCharPlatform().ref(), MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)
	require.Equal(t, 1, entry.Episodes[0].ProgressNumber)
	require.Nil(t, entry.NextEpisode, "progress 1, and episode 1 has progress number 1")
}

func TestCharFindDiscrepancy(t *testing.T) {
	cases := []struct {
		name     string
		episodes int
		main     int
		specials []string
		want     anime.Discrepancy
	}{
		{"same count", 12, 12, nil, anime.DiscrepancyNone},
		{"AniDB has more", 10, 12, nil, anime.DiscrepancyAniDBHasMore},
		{"AniList counts episode 0", 13, 12, []string{"S1"}, anime.DiscrepancyAniListCountsEpisodeZero},
		{"one more without S1", 13, 12, nil, anime.DiscrepancyNone},
		{"AniList counts specials", 14, 12, []string{"S1", "S2"}, anime.DiscrepancyAniListCountsSpecials},
		{"two more with only S1", 14, 12, []string{"S1"}, anime.DiscrepancyNone},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			media := charMedia(9106, "D", withEpisodes(c.episodes))
			require.Equal(t, c.want, anime.FindDiscrepancy(media, charMetadata(media, c.main, c.specials...)))
		})
	}
	require.Equal(t, anime.DiscrepancyNone, anime.FindDiscrepancy(nil, nil))
	require.Equal(t, anime.DiscrepancyNone, anime.FindDiscrepancy(charMedia(1, "x"), &metadata.AnimeMetadata{}))
}

func TestCharNewEntryListData(t *testing.T) {
	status := anilist.MediaListStatusCompleted
	progress, repeat, created, updated := 12, 2, 100, 200
	score := 9.5
	year, month, day := 2020, 4, 5
	data := anime.NewEntryListData(&anilist.AnimeListEntry{
		Progress: &progress, Repeat: &repeat, Score: &score, Status: &status,
		CreatedAt: &created, UpdatedAt: &updated,
		StartedAt:   &anilist.AnimeCollection_MediaListCollection_Lists_Entries_StartedAt{Year: &year, Month: &month, Day: &day},
		CompletedAt: &anilist.AnimeCollection_MediaListCollection_Lists_Entries_CompletedAt{Year: &year},
	})
	require.Equal(t, 12, data.Progress)
	require.Equal(t, 9.5, data.Score)
	require.Equal(t, 2, data.Repeat)
	require.Equal(t, &status, data.Status)
	require.Equal(t, &created, data.CreatedAt)
	require.Equal(t, &updated, data.UpdatedAt)
	require.Equal(t, startedAtString(year, month, day), data.StartedAt)
	require.Equal(t, startedAtString(year, 0, 0), data.CompletedAt)

	empty := anime.NewEntryListData(&anilist.AnimeListEntry{})
	require.Zero(t, empty.Progress)
	require.Empty(t, empty.StartedAt)
	require.Empty(t, empty.CompletedAt)
}

func startedAtString(year, month, day int) string {
	d := &anilist.AnimeCollection_MediaListCollection_Lists_Entries_StartedAt{Year: &year}
	if month != 0 {
		d.Month = &month
	}
	if day != 0 {
		d.Day = &day
	}
	return anilist.ToEntryStartDate(d)
}

// The Entry helpers that pick the next and the latest episode.
func TestCharEntryHelpers(t *testing.T) {
	show := charMedia(9107, "Helpers")
	mainFile := func(ep int) *localfile.LocalFile {
		return charFile(show.ID, "/library/H/H - x.mkv", ep, "", localfile.LocalFileTypeMain)
	}
	special := &anime.Episode{EpisodeNumber: 1, ProgressNumber: 0, LocalFile: charFile(show.ID, "/library/H/H - S1.mkv", 1, "S1", localfile.LocalFileTypeSpecial)}
	ep1 := &anime.Episode{EpisodeNumber: 1, ProgressNumber: 1, LocalFile: mainFile(1)}
	ep2 := &anime.Episode{EpisodeNumber: 2, ProgressNumber: 2, LocalFile: mainFile(2)}

	e := &anime.Entry{Episodes: []*anime.Episode{special, ep1, ep2}, EntryListData: &anime.EntryListData{Progress: 1}, LocalFiles: []*localfile.LocalFile{special.LocalFile, ep1.LocalFile, ep2.LocalFile}}

	// Odd: FindMainEpisodes filters the main episodes but returns all of them.
	mainEps, ok := e.FindMainEpisodes()
	require.True(t, ok)
	require.Len(t, mainEps, 3)

	next, ok := e.FindNextEpisode()
	require.True(t, ok)
	require.Same(t, ep2, next)
	latest, ok := e.FindLatestEpisode()
	require.True(t, ok)
	require.Same(t, ep2, latest)
	require.False(t, e.HasWatchedAll())
	e.EntryListData.Progress = 2
	require.True(t, e.HasWatchedAll())

	// With progress -1 the special (progress number 0) would be the "next" episode.
	e.EntryListData.Progress = -1
	next, ok = e.FindNextEpisode()
	require.True(t, ok)
	require.Same(t, special, next)

	latestFile, ok := e.FindLatestLocalFile()
	require.True(t, ok)
	require.Same(t, ep2.LocalFile, latestFile)
	mainFiles, ok := e.FindMainLocalFiles()
	require.True(t, ok)
	require.Len(t, mainFiles, 2)
	allFiles, ok := e.FindLocalFiles()
	require.True(t, ok)
	require.Len(t, allFiles, 3)
	eps, ok := e.FindEpisodes()
	require.True(t, ok)
	require.Len(t, eps, 3)

	empty := &anime.Entry{}
	_, ok = empty.FindNextEpisode()
	require.False(t, ok)
	_, ok = empty.FindLatestEpisode()
	require.False(t, ok)
	_, ok = empty.FindLocalFiles()
	require.False(t, ok)
	_, ok = empty.FindEpisodes()
	require.False(t, ok)
	require.False(t, empty.HasWatchedAll())
	require.False(t, empty.IsDownloaded())
	require.Zero(t, empty.GetCurrentProgress())

	// Odd: with an empty (not nil) episode list, FindLatestEpisode and HasWatchedAll panic
	// (index out of range).
	emptyList := &anime.Entry{Episodes: []*anime.Episode{}}
	require.Panics(t, func() { emptyList.HasWatchedAll() })
}

// NewSimpleEntry builds the entry from the local files only, without AniDB metadata.
func TestCharNewSimpleEntry(t *testing.T) {
	mp := newCharMetadataProvider(t)
	show := charMedia(9108, "Simple Show")
	year := 2021
	collection := charCollection(charEntry{media: show, status: anilist.MediaListStatusCurrent, progress: 1})
	collection.MediaListCollection.Lists[0].Entries[0].StartedAt = &anilist.AnimeCollection_MediaListCollection_Lists_Entries_StartedAt{Year: &year}

	entry, err := anime.NewSimpleEntry(t.Context(), &anime.NewSimpleAnimeEntryOptions{
		MediaId:             show.ID,
		LocalFiles:          charMainFiles(show.ID, "Simple Show", 2, 1),
		AnimeCollection:     collection,
		PlatformRef:         newCharPlatform().ref(),
		MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)
	require.Equal(t, []int{1, 2}, episodeNumbers(entry.Episodes))
	require.NotNil(t, entry.NextEpisode)
	require.Equal(t, 2, entry.NextEpisode.EpisodeNumber)
	require.Equal(t, 1, entry.GetCurrentProgress())
	require.True(t, entry.IsInAnimeCollection())
	require.Equal(t, startedAtString(year, 0, 0), entry.EntryListData.StartedAt)
	require.Zero(t, mp.calls[show.ID], "NewSimpleEntry never asks for metadata")

	latest, ok := entry.FindLatestEpisode()
	require.True(t, ok)
	require.Equal(t, 2, latest.EpisodeNumber)
	latestFile, ok := entry.FindLatestLocalFile()
	require.True(t, ok)
	require.Equal(t, 2, latestFile.GetEpisodeNumber())
}

// NewEntryLibraryData summarises an anime's files.
func TestCharNewEntryLibraryData(t *testing.T) {
	files := charMainFiles(9109, "Lib Show", 1, 2, 3)
	files = append(files, charFile(9109, "/library/Lib Show/Lib Show - S01.mkv", 1, "S1", localfile.LocalFileTypeSpecial))
	for _, lf := range files {
		lf.Locked = true
	}

	data, ok := anime.NewEntryLibraryData(&anime.NewEntryLibraryDataOptions{EntryLocalFiles: files, MediaId: 9109, CurrentProgress: 1})
	require.True(t, ok)
	require.True(t, data.AllFilesLocked)
	require.Equal(t, "/library/Lib Show", data.SharedPath)
	require.Equal(t, 2, data.UnwatchedCount)
	require.Equal(t, 3, data.MainFileCount)

	// The shared path is the first file's folder, even when the others are elsewhere.
	files[1].Path = "/elsewhere/Lib Show - 02.mkv"
	files[0].Locked = false
	data, ok = anime.NewEntryLibraryData(&anime.NewEntryLibraryDataOptions{EntryLocalFiles: files, MediaId: 9109})
	require.True(t, ok)
	require.False(t, data.AllFilesLocked)
	require.Equal(t, "/library/Lib Show", data.SharedPath)

	// Files of another anime: shared path, but no counts.
	data, ok = anime.NewEntryLibraryData(&anime.NewEntryLibraryDataOptions{EntryLocalFiles: files, MediaId: 1})
	require.True(t, ok)
	require.Zero(t, data.MainFileCount)
	require.Zero(t, data.UnwatchedCount)

	data, ok = anime.NewEntryLibraryData(&anime.NewEntryLibraryDataOptions{MediaId: 9109})
	require.False(t, ok)
	require.Nil(t, data)
}
