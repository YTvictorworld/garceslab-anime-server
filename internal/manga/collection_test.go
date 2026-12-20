package manga_test

import (
	"testing"

	"seanime/internal/manga"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/testmocks"
	"seanime/internal/util"

	"github.com/stretchr/testify/require"
)

func mangaList(status anilist.MediaListStatus, entries ...*anilist.MangaListEntry) *anilist.MangaList {
	return &anilist.MangaList{Status: new(status), Entries: entries}
}

func mangaEntry(id int, title string, status anilist.MediaListStatus) *anilist.MangaListEntry {
	return &anilist.MangaListEntry{
		ID:       id,
		Media:    testmocks.NewBaseMangaBuilder(id, title).WithChapters(10).Build(),
		Progress: new(3),
		Score:    new(0.0),
		Status:   new(status),
	}
}

func newMangaCollection(t *testing.T, lists ...*anilist.MangaList) *manga.Collection {
	t.Helper()
	coll, err := manga.NewCollection(&manga.NewCollectionOptions{
		MangaCollection: &anilist.MangaCollection{
			MediaListCollection: &anilist.MangaCollection_MediaListCollection{Lists: lists},
		},
		PlatformRef: util.NewRef[platform.Platform](testmocks.NewFakePlatformBuilder().Build()),
	})
	require.NoError(t, err)
	require.NotNil(t, coll)
	return coll
}

func findList(coll *manga.Collection, status anilist.MediaListStatus) *manga.CollectionList {
	for _, l := range coll.Lists {
		if l.Status == status {
			return l
		}
	}
	return nil
}

func entryIDs(l *manga.CollectionList) []int {
	ids := make([]int, 0, len(l.Entries))
	for _, e := range l.Entries {
		ids = append(ids, e.MediaId)
	}
	return ids
}

// Regression test for #178 (the manga side of #163): with nothing in "Reading", a manga being
// reread (REPEATING) vanished from the lists: the REPEATING list was merged into the CURRENT one
// only when that existed, and removed in any case. Now it becomes the "Reading" list (a copy
// with the CURRENT status and type), and the entry keeps its real status.
func TestNewCollectionRepeatingOnly(t *testing.T) {
	coll := newMangaCollection(t,
		mangaList(anilist.MediaListStatusRepeating, mangaEntry(178, "Reread Manga", anilist.MediaListStatusRepeating)),
		mangaList(anilist.MediaListStatusCompleted, mangaEntry(1780, "Done Manga", anilist.MediaListStatusCompleted)),
	)

	require.Len(t, coll.Lists, 2, "Reading and Completed")
	require.Nil(t, findList(coll, anilist.MediaListStatusRepeating))
	reading := findList(coll, anilist.MediaListStatusCurrent)
	require.NotNil(t, reading, "the reread manga is in a Reading list")
	require.Equal(t, anilist.MediaListStatusCurrent, reading.Type)
	require.Equal(t, []int{178}, entryIDs(reading))
	require.Equal(t, anilist.MediaListStatusRepeating, *reading.Entries[0].EntryListData.Status, "the entry is still being reread")
	require.Equal(t, []int{1780}, entryIDs(findList(coll, anilist.MediaListStatusCompleted)))
}

// With something in "Reading", the reread manga are merged into it (unchanged behaviour).
func TestNewCollectionRepeatingMergedIntoCurrent(t *testing.T) {
	coll := newMangaCollection(t,
		mangaList(anilist.MediaListStatusCurrent, mangaEntry(1, "A Reading", anilist.MediaListStatusCurrent)),
		mangaList(anilist.MediaListStatusRepeating, mangaEntry(2, "B Reread", anilist.MediaListStatusRepeating)),
	)

	require.Len(t, coll.Lists, 1)
	reading := findList(coll, anilist.MediaListStatusCurrent)
	require.NotNil(t, reading)
	require.ElementsMatch(t, []int{1, 2}, entryIDs(reading))
}

// An empty REPEATING list adds no Reading list.
func TestNewCollectionEmptyRepeating(t *testing.T) {
	coll := newMangaCollection(t,
		mangaList(anilist.MediaListStatusRepeating),
		mangaList(anilist.MediaListStatusPaused, mangaEntry(3, "Paused", anilist.MediaListStatusPaused)),
	)

	require.Len(t, coll.Lists, 1)
	require.NotNil(t, findList(coll, anilist.MediaListStatusPaused))
	require.Nil(t, findList(coll, anilist.MediaListStatusCurrent))
}
