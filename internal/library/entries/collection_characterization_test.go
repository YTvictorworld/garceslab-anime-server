package anime_test

import (
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/releases/localfile"
	"testing"

	"github.com/stretchr/testify/require"
)

func findLibraryList(lists []*anime.LibraryCollectionList, status anilist.MediaListStatus) *anime.LibraryCollectionList {
	for _, l := range lists {
		if l.Status == status {
			return l
		}
	}
	return nil
}

func libraryEntryIDs(list *anime.LibraryCollectionList) []int {
	ret := make([]int, 0)
	for _, e := range list.Entries {
		ret = append(ret, e.MediaId)
	}
	return ret
}

// NewLibraryCollection groups the local files by AniList list, and builds the stats, the
// "continue watching" row and the unmatched, unknown and ignored files.
func TestCharNewLibraryCollection(t *testing.T) {
	mp := newCharMetadataProvider(t)

	watching := charMedia(9401, "B Watching", withEpisodes(3))
	watchingDone := charMedia(9402, "C Watched All", withEpisodes(2))
	rewatching := charMedia(9403, "A Rewatching", withEpisodes(2))
	movie := charMedia(9404, "D Movie", withFormat(anilist.MediaFormatMovie), withEpisodes(1))
	ova := charMedia(9405, "E OVA", withFormat(anilist.MediaFormatOva), withEpisodes(1))
	noFiles := charMedia(9406, "F No Files")
	paused := charMedia(9407, "G Paused", withEpisodes(2))
	for _, m := range []*anilist.BaseAnime{watching, watchingDone, rewatching, movie, ova, paused} {
		mp.set(m.ID, charMetadata(m, *m.Episodes))
	}

	collection := charCollection(
		charEntry{media: watching, status: anilist.MediaListStatusCurrent, progress: 1},
		charEntry{media: watchingDone, status: anilist.MediaListStatusCurrent, progress: 2},
		charEntry{media: noFiles, status: anilist.MediaListStatusCurrent},
		charEntry{media: rewatching, status: anilist.MediaListStatusRepeating, progress: 0},
		charEntry{media: movie, status: anilist.MediaListStatusCompleted, progress: 1},
		charEntry{media: ova, status: anilist.MediaListStatusPlanning},
		charEntry{media: paused, status: anilist.MediaListStatusPaused},
	)

	files := []*localfile.LocalFile{}
	files = append(files, charMainFiles(watching.ID, "B Watching", 1, 2)...)
	files = append(files, charMainFiles(watchingDone.ID, "C Watched All", 1, 2)...)
	files = append(files, charMainFiles(rewatching.ID, "A Rewatching", 1, 2)...)
	files = append(files, charMainFiles(movie.ID, "D Movie", 1)...)
	files = append(files, charMainFiles(ova.ID, "E OVA", 1)...)
	files = append(files, charMainFiles(paused.ID, "G Paused", 1)...)
	files = append(files, charMainFiles(8888, "Not In List", 1)...)
	unmatchedB := charFile(0, "/library/Unmatched B/b.mkv", 0, "", localfile.LocalFileTypeMain)
	unmatchedA1 := charFile(0, "/library/Unmatched A/a1.mkv", 0, "", localfile.LocalFileTypeMain)
	unmatchedA2 := charFile(0, "/library/Unmatched A/a2.mkv", 0, "", localfile.LocalFileTypeMain)
	ignoredZ := charFile(0, "/library/Ignored/z.mkv", 0, "", localfile.LocalFileTypeMain)
	ignoredZ.Ignored = true
	ignoredMatched := charFile(watching.ID, "/library/Ignored/a.mkv", 9, "9", localfile.LocalFileTypeMain)
	ignoredMatched.Ignored = true
	files = append(files, unmatchedB, unmatchedA1, unmatchedA2, ignoredZ, ignoredMatched)

	lc, err := anime.NewLibraryCollection(t.Context(), &anime.NewLibraryCollectionOptions{
		AnimeCollection:     collection,
		LocalFiles:          files,
		PlatformRef:         newCharPlatform().ref(),
		MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)

	// Lists keep the collection's order; "repeating" is merged into "current" and removed.
	var statuses []anilist.MediaListStatus
	for _, l := range lc.Lists {
		statuses = append(statuses, l.Status)
	}
	require.Equal(t, []anilist.MediaListStatus{
		anilist.MediaListStatusCurrent, anilist.MediaListStatusCompleted,
		anilist.MediaListStatusPlanning, anilist.MediaListStatusPaused,
	}, statuses)

	// Only entries with files; sorted by title, then the repeating entries appended at the end.
	current := findLibraryList(lc.Lists, anilist.MediaListStatusCurrent)
	require.Equal(t, anilist.MediaListStatusCurrent, current.Type)
	require.Equal(t, []int{watching.ID, watchingDone.ID, rewatching.ID}, libraryEntryIDs(current))
	// The ignored file counts in its anime's library data (2 main files + the ignored one).
	require.Equal(t, 3, current.Entries[0].EntryLibraryData.MainFileCount)
	require.Equal(t, 1, current.Entries[0].EntryListData.Progress)

	// Stats: every listed entry, by format; all files, including unmatched and ignored ones.
	require.Equal(t, &anime.LibraryCollectionStats{
		TotalEntries: 6, TotalFiles: len(files), TotalShows: 4, TotalMovies: 1, TotalSpecials: 1,
	}, lc.Stats)

	// Continue watching: current entries (repeating ones included) that aren't fully watched,
	// sorted by progress (highest first), with their next episode.
	require.Len(t, lc.ContinueWatchingList, 2)
	got := map[int]int{}
	for _, ep := range lc.ContinueWatchingList {
		got[ep.BaseAnime.ID] = ep.EpisodeNumber
	}
	require.Equal(t, map[int]int{watching.ID: 2, rewatching.ID: 1}, got)
	require.Equal(t, watching.ID, lc.ContinueWatchingList[0].BaseAnime.ID, "progress 1 comes before progress 0")

	// Unmatched: media ID 0 and not ignored, grouped by folder, sorted.
	require.ElementsMatch(t, []*localfile.LocalFile{unmatchedB, unmatchedA1, unmatchedA2}, lc.UnmatchedLocalFiles)
	require.Len(t, lc.UnmatchedGroups, 2)
	require.Equal(t, "/library/Unmatched A", lc.UnmatchedGroups[0].Dir)
	require.Len(t, lc.UnmatchedGroups[0].LocalFiles, 2)
	require.Empty(t, lc.UnmatchedGroups[0].Suggestions)
	require.Equal(t, "/library/Unmatched B", lc.UnmatchedGroups[1].Dir)

	// Ignored: sorted by path, matched or not.
	require.Equal(t, []*localfile.LocalFile{ignoredMatched, ignoredZ}, lc.IgnoredLocalFiles)

	// Unknown: files of an anime that isn't in any list.
	require.Len(t, lc.UnknownGroups, 1)
	require.Equal(t, 8888, lc.UnknownGroups[0].MediaId)
	require.Len(t, lc.UnknownGroups[0].LocalFiles, 1)
}

// A repeating list without a current list. The code means to turn it into the current list,
// but it vanishes instead (see below).
func TestCharNewLibraryCollectionRepeatingOnly(t *testing.T) {
	mp := newCharMetadataProvider(t)
	show := charMedia(9408, "Only Repeating", withEpisodes(2))
	mp.set(show.ID, charMetadata(show, 2))
	lc, err := anime.NewLibraryCollection(t.Context(), &anime.NewLibraryCollectionOptions{
		AnimeCollection:     charCollection(charEntry{media: show, status: anilist.MediaListStatusRepeating}),
		LocalFiles:          charMainFiles(show.ID, "Only Repeating", 1),
		PlatformRef:         newCharPlatform().ref(),
		MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)
	// #163 (fixed): with nothing in "Watching", the repeating list becomes the "Watching" list
	// (status and type CURRENT). It used to keep its REPEATING status, so the filter that removes
	// the repeating list removed it too: the anime vanished from the library lists and from
	// "continue watching".
	require.Len(t, lc.Lists, 1, "one list, not a copy of it as well")
	require.Equal(t, anilist.MediaListStatusCurrent, lc.Lists[0].Status)
	require.Equal(t, anilist.MediaListStatusCurrent, lc.Lists[0].Type)
	require.Equal(t, []int{show.ID}, libraryEntryIDs(lc.Lists[0]))
	require.Nil(t, findLibraryList(lc.Lists, anilist.MediaListStatusRepeating))
	require.Equal(t, anilist.MediaListStatusRepeating, *lc.Lists[0].Entries[0].EntryListData.Status, "the entry itself is still being rewatched")
	require.Len(t, lc.ContinueWatchingList, 1)
	require.Equal(t, show.ID, lc.ContinueWatchingList[0].BaseAnime.ID)
	require.Equal(t, 1, lc.ContinueWatchingList[0].EpisodeNumber, "progress 0: the next episode is 1, which is downloaded")
	require.Equal(t, 1, lc.Stats.TotalEntries)
	require.Empty(t, lc.UnknownGroups, "its files aren't unknown either: the anime is in the collection")
}

// An empty library still has empty (not nil) lists.
func TestCharNewLibraryCollectionEmpty(t *testing.T) {
	mp := newCharMetadataProvider(t)
	lc, err := anime.NewLibraryCollection(t.Context(), &anime.NewLibraryCollectionOptions{
		AnimeCollection:     charCollection(),
		PlatformRef:         newCharPlatform().ref(),
		MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)
	require.NotNil(t, lc.Lists)
	require.Empty(t, lc.Lists)
	require.NotNil(t, lc.ContinueWatchingList)
	require.Empty(t, lc.ContinueWatchingList)
	require.NotNil(t, lc.UnknownGroups)
	require.NotNil(t, lc.UnmatchedGroups)
	require.Equal(t, &anime.LibraryCollectionStats{}, lc.Stats)
	require.Nil(t, lc.Stream)
}

// NewMissingEpisodes lists, per anime being watched, the first episode not downloaded yet.
func TestCharNewMissingEpisodes(t *testing.T) {
	mp := newCharMetadataProvider(t)
	behind := charMedia(9501, "Behind", withEpisodes(5))
	upToDate := charMedia(9502, "Up To Date", withEpisodes(2))
	dropped := charMedia(9503, "Dropped", withEpisodes(5))
	completed := charMedia(9504, "Completed", withEpisodes(5))
	paused := charMedia(9505, "Paused", withEpisodes(5))
	silenced := charMedia(9506, "Silenced", withEpisodes(4))
	noMeta := charMedia(9507, "No Meta", withEpisodes(4))
	for _, m := range []*anilist.BaseAnime{behind, upToDate, dropped, completed, paused, silenced} {
		mp.set(m.ID, charMetadata(m, *m.Episodes))
	}
	collection := charCollection(
		charEntry{media: behind, status: anilist.MediaListStatusCurrent, progress: 1},
		charEntry{media: upToDate, status: anilist.MediaListStatusCurrent, progress: 2},
		charEntry{media: dropped, status: anilist.MediaListStatusDropped},
		charEntry{media: completed, status: anilist.MediaListStatusCompleted},
		charEntry{media: paused, status: anilist.MediaListStatusPaused},
		charEntry{media: silenced, status: anilist.MediaListStatusCurrent},
		charEntry{media: noMeta, status: anilist.MediaListStatusCurrent},
	)
	files := []*localfile.LocalFile{}
	files = append(files, charMainFiles(behind.ID, "Behind", 1, 2)...)
	files = append(files, charMainFiles(upToDate.ID, "Up To Date", 1, 2)...)
	files = append(files, charMainFiles(dropped.ID, "Dropped", 1)...)
	files = append(files, charMainFiles(completed.ID, "Completed", 1)...)
	files = append(files, charMainFiles(paused.ID, "Paused", 1)...)
	files = append(files, charMainFiles(silenced.ID, "Silenced", 1)...)
	files = append(files, charMainFiles(noMeta.ID, "No Meta", 1)...)
	files = append(files, charMainFiles(7777, "Not Listed", 1)...)

	missing := anime.NewMissingEpisodes(&anime.NewMissingEpisodesOptions{
		AnimeCollection:     collection,
		LocalFiles:          files,
		SilencedMediaIds:    []int{silenced.ID},
		MetadataProviderRef: mp.ref(),
	})
	require.NotNil(t, missing)

	// Dropped and Completed are left out; Paused is not. One episode per anime, "& N more"
	// when more are missing, sorted by media ID.
	type item struct {
		id      int
		episode int
		title   string
		group   bool
	}
	var got []item
	for _, ep := range missing.Episodes {
		got = append(got, item{ep.BaseAnime.ID, ep.EpisodeNumber, ep.DisplayTitle, ep.IsMissingGroup})
	}
	require.Equal(t, []item{
		{behind.ID, 3, "Episode 3 & 2 more", true},
		{paused.ID, 2, "Episode 2 & 3 more", true},
	}, got)

	require.Len(t, missing.SilencedEpisodes, 1)
	require.Equal(t, silenced.ID, missing.SilencedEpisodes[0].BaseAnime.ID)
	require.Equal(t, 2, missing.SilencedEpisodes[0].EpisodeNumber)
	require.Equal(t, "Episode 2 & 2 more", missing.SilencedEpisodes[0].DisplayTitle)
}

// NewUpcomingEpisodes lists the next airing episode of each anime in the collection.
func TestCharNewUpcomingEpisodes(t *testing.T) {
	mp := newCharMetadataProvider(t)
	soon := charMedia(9601, "Soon", withStatus(anilist.MediaStatusReleasing), withNextAiring(5, 1_700_000_100, 100))
	later := charMedia(9602, "Later", withStatus(anilist.MediaStatusReleasing), withNextAiring(2, 1_700_000_900, 900))
	dropped := charMedia(9603, "Dropped", withStatus(anilist.MediaStatusReleasing), withNextAiring(3, 1_700_000_050, 50))
	completed := charMedia(9604, "Completed", withStatus(anilist.MediaStatusReleasing), withNextAiring(7, 1_700_000_500, 500))
	finished := charMedia(9605, "Finished")
	m := charMetadata(soon, 5)
	m.Episodes["5"].Image = "https://img.invalid/soon5.jpg"
	mp.set(soon.ID, m)

	upcoming := anime.NewUpcomingEpisodes(&anime.NewUpcomingEpisodesOptions{
		AnimeCollection: charCollection(
			charEntry{media: later, status: anilist.MediaListStatusCurrent},
			charEntry{media: soon, status: anilist.MediaListStatusPlanning},
			charEntry{media: dropped, status: anilist.MediaListStatusDropped},
			charEntry{media: completed, status: anilist.MediaListStatusCompleted},
			charEntry{media: finished, status: anilist.MediaListStatusCurrent},
		),
		MetadataProviderRef: mp.ref(),
	})
	require.NotNil(t, upcoming)

	// Only Dropped is left out (Completed stays); sorted by time until airing.
	var ids []int
	for _, ep := range upcoming.Episodes {
		ids = append(ids, ep.MediaId)
	}
	require.Equal(t, []int{soon.ID, completed.ID, later.ID}, ids)

	first := upcoming.Episodes[0]
	require.Equal(t, 5, first.EpisodeNumber)
	require.Equal(t, int64(1_700_000_100), first.AiringAt)
	require.Equal(t, 100, first.TimeUntilAiring)
	require.Same(t, soon, first.BaseAnime)
	require.NotNil(t, first.EpisodeMetadata)
	require.Equal(t, "https://img.invalid/soon5.jpg", first.EpisodeMetadata.Image)
	require.Nil(t, upcoming.Episodes[2].EpisodeMetadata, "no metadata: no episode metadata")
}
