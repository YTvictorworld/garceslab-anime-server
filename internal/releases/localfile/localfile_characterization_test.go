package localfile_test

import (
	"seanime/internal/releases/localfile"
	"testing"

	"github.com/stretchr/testify/require"
)

// The LocalFile getters and checks that the rest of the server uses (autoselect, the torrent
// analyzer, debrid, the scanner).
func TestCharLocalFileHelpers(t *testing.T) {
	lf := charFile(1, "/library/Show/[Group] Show - 03 - Title [1080p].mkv", 3, "3", localfile.LocalFileTypeMain)
	require.True(t, lf.IsParsedEpisodeValid())
	require.Equal(t, "Title", lf.GetParsedEpisodeTitle())
	require.Equal(t, localfile.LocalFileTypeMain, lf.GetType())
	require.True(t, lf.IsMain())
	require.Same(t, lf.Metadata, lf.GetMetadata())
	require.Equal(t, "3", lf.GetAniDBEpisode())
	require.Equal(t, lf.Path, lf.GetPath())
	require.Same(t, lf.ParsedData, lf.GetParsedData())
	require.False(t, lf.IsLocked())
	require.False(t, lf.IsIgnored())
	lf.Locked, lf.Ignored = true, true
	require.True(t, lf.IsLocked())
	require.True(t, lf.IsIgnored())
	require.True(t, lf.HasSamePath(lf.Path))
	require.False(t, lf.HasSamePath("/library/Show/other.mkv"))

	other := charFile(1, lf.Path, 4, "4", localfile.LocalFileTypeMain)
	require.True(t, lf.IsIncluded([]*localfile.LocalFile{charFile(1, "/x.mkv", 1, "1", localfile.LocalFileTypeMain), other}), "same path")
	require.False(t, lf.IsIncluded(nil))

	// HasBeenWatched: episode 0 isn't watched at progress 0.
	require.False(t, lf.HasBeenWatched(2))
	require.True(t, lf.HasBeenWatched(3))
	zero := charFile(1, "/library/Show/Show - 00.mkv", 0, "S1", localfile.LocalFileTypeMain)
	require.False(t, zero.HasBeenWatched(0))
	require.True(t, zero.HasBeenWatched(1))
	require.False(t, (&localfile.LocalFile{}).HasBeenWatched(10), "no metadata")
	require.Equal(t, -1, (&localfile.LocalFile{}).GetEpisodeNumber())
	require.Empty(t, (&localfile.LocalFile{}).GetParsedEpisodeTitle())
	var nilFile *localfile.LocalFile
	require.False(t, nilFile.IsParsedEpisodeValid())

	// NC and specials, guessed from the file name without the group and the episode title.
	require.True(t, charFile(1, "/library/Show/[Group] Show - NCOP 1 [1080p].mkv", 0, "", localfile.LocalFileTypeNC).IsProbablyNC())
	require.False(t, lf.IsProbablyNC())
	require.True(t, charFile(1, "/library/Show/[Group] Show - OVA [1080p].mkv", 0, "", localfile.LocalFileTypeSpecial).IsProbablySpecial())
	require.False(t, lf.IsProbablySpecial())

	// NewLocalFileS picks the library root that contains the file.
	s := localfile.NewLocalFileS("/b/Show/Show - 01.mkv", []string{"/a", "/b"})
	require.Equal(t, "Show - 01.mkv", s.Name)
	require.Equal(t, "Show", s.ParsedData.Title)
	require.Len(t, s.ParsedFolderData, 1)
	require.Equal(t, "Show", s.ParsedFolderData[0].Title)
}

// The helpers over a list of local files.
func TestCharLocalFileListHelpers(t *testing.T) {
	a := charMainFiles(1, "A", 1, 2, 3)
	b := charMainFiles(2, "B", 1)
	unmatched := charFile(0, "/library/U/u.mkv", 0, "", localfile.LocalFileTypeMain)
	all := append(append(append([]*localfile.LocalFile{}, a...), b...), unmatched)

	require.Len(t, localfile.GetLocalFilesFromMediaId(all, 1), 3)
	require.Empty(t, localfile.GetLocalFilesFromMediaId(all, 3))
	grouped := localfile.GroupLocalFilesByMediaID(all)
	require.Len(t, grouped, 3)
	require.Len(t, grouped[0], 1)

	// Odd: the result starts with one 0 per group (the slice is made with a length, then
	// appended to), followed by the IDs; 0 itself isn't added again.
	ids := localfile.GetMediaIdsFromLocalFiles(all)
	require.Len(t, ids, 5)
	require.Equal(t, []int{0, 0, 0}, ids[:3])
	require.ElementsMatch(t, []int{1, 2}, ids[3:])

	// Unique titles, without folder names such as "Specials".
	special := localfile.NewLocalFile("/library/Specials/Specials.mkv", "/library")
	titles := localfile.GetUniqueAnimeTitlesFromLocalFiles(append(append([]*localfile.LocalFile{}, a...), special))
	require.Equal(t, []string{"A"}, titles)

	// The latest main file needs a parsed episode; non-main files don't count.
	nc := charFile(1, "/library/A/A - NCOP.mkv", 99, "OP1", localfile.LocalFileTypeNC)
	latest, ok := localfile.FindLatestLocalFileFromGroup(append(append([]*localfile.LocalFile{}, a...), nc))
	require.True(t, ok)
	require.Equal(t, 3, latest.GetEpisodeNumber())
	require.True(t, localfile.IsLocalFileGroupValidEntry(a))
	noParsedEpisode := charFile(1, "/library/A/Movie.mkv", 1, "1", localfile.LocalFileTypeMain)
	noParsedEpisode.ParsedData.Episode = ""
	require.False(t, localfile.IsLocalFileGroupValidEntry([]*localfile.LocalFile{noParsedEpisode, nc}))
	_, ok = localfile.FindLatestLocalFileFromGroup([]*localfile.LocalFile{noParsedEpisode})
	require.False(t, ok)
	_, ok = localfile.FindLatestLocalFileFromGroup(nil)
	require.False(t, ok)
}

// The wrapper groups local files by anime; its entries answer "what's next" questions.
func TestCharLocalFileWrapperEntries(t *testing.T) {
	files := charMainFiles(1, "A", 2, 1, 3)
	files = append(files, charFile(1, "/library/A/A - S01.mkv", 1, "S1", localfile.LocalFileTypeSpecial))
	unmatched := charFile(0, "/library/U/u.mkv", 0, "", localfile.LocalFileTypeMain)
	lfw := localfile.NewLocalFileWrapper(append(files, unmatched))
	require.Len(t, lfw.GetLocalFiles(), 5)
	require.Equal(t, []*localfile.LocalFile{unmatched}, lfw.GetUnmatchedLocalFiles())
	require.Len(t, lfw.GetLocalEntries(), 1)

	e, ok := lfw.GetLocalEntryById(1)
	require.True(t, ok)
	require.Equal(t, 1, e.GetMediaId())
	require.Len(t, e.GetLocalFiles(), 4)
	require.True(t, e.HasMainLocalFiles())

	unwatched := e.GetUnwatchedLocalFiles(1)
	require.Len(t, unwatched, 2)
	first, ok := e.GetFirstUnwatchedLocalFiles(1)
	require.True(t, ok)
	require.Equal(t, 2, first.GetEpisodeNumber())
	_, ok = e.GetFirstUnwatchedLocalFiles(3)
	require.False(t, ok)

	// With an episode 0, the progress counts it: progress 1 means episode 0 was watched.
	withZero := append(charMainFiles(5, "Z", 1, 2), charFile(5, "/library/Z/Z - 00.mkv", 0, "S1", localfile.LocalFileTypeMain))
	z, ok := localfile.NewLocalFileWrapper(withZero).GetLocalEntryById(5)
	require.True(t, ok)
	require.Len(t, z.GetUnwatchedLocalFiles(1), 2, "episodes 1 and 2")
	firstZ, ok := z.GetFirstUnwatchedLocalFiles(1)
	require.True(t, ok)
	require.Equal(t, 1, firstZ.GetEpisodeNumber())

	onlySpecials, ok := localfile.NewLocalFileWrapper([]*localfile.LocalFile{charFile(6, "/library/S/S - S01.mkv", 1, "S1", localfile.LocalFileTypeSpecial)}).GetLocalEntryById(6)
	require.True(t, ok)
	require.False(t, onlySpecials.HasMainLocalFiles())
	require.Empty(t, onlySpecials.GetUnwatchedLocalFiles(0))
}
