package anime_test

import (
	"context"
	"errors"
	"runtime"
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/catalog/anime"
	"seanime/internal/catalog/customsource"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/releases/localfile"
	"seanime/internal/util/limiter"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/stretchr/testify/require"
)

// GetScheduleItems for each list status.
//
// #158 (fixed in S-17a): Completed, Paused and Dropped anime stay out of the schedule. Before the
// fix only Dropped ones did, so finished and paused anime still showed up.
func TestCharGetScheduleItemsByListStatus(t *testing.T) {
	cases := []struct {
		status anilist.MediaListStatus
		shown  bool
	}{
		{anilist.MediaListStatusCurrent, true},
		{anilist.MediaListStatusPlanning, true},
		{anilist.MediaListStatusRepeating, true},
		{anilist.MediaListStatusCompleted, false}, // #158 (fixed): was shown
		{anilist.MediaListStatusPaused, false},    // #158 (fixed): was shown
		{anilist.MediaListStatusDropped, false},
	}
	for _, c := range cases {
		t.Run(string(c.status), func(t *testing.T) {
			media := charMedia(9701, "Scheduled", withEpisodes(12), withStatus(anilist.MediaStatusReleasing))
			collection := charCollection(charEntry{media: media, status: c.status})
			schedule := &anilist.AnimeAiringSchedule{
				Ongoing: &anilist.AnimeAiringSchedule_Ongoing{Media: []*anilist.AnimeSchedule{
					newAnimeSchedule(media.ID, nil, []*anilist.AnimeSchedule_Upcoming_Nodes{newUpcomingScheduleNode(1_700_000_000, 3, 60)}),
				}},
			}
			items := anime.GetScheduleItems(schedule, collection)
			if c.shown {
				require.Len(t, items, 1)
			} else {
				require.Empty(t, items)
			}
		})
	}

	// An entry without a list status is left out too.
	media := charMedia(9702, "No Status")
	collection := charCollection(charEntry{media: media, status: anilist.MediaListStatusCurrent})
	collection.MediaListCollection.Lists[0].Entries[0].Status = nil
	schedule := &anilist.AnimeAiringSchedule{Ongoing: &anilist.AnimeAiringSchedule_Ongoing{Media: []*anilist.AnimeSchedule{
		newAnimeSchedule(media.ID, nil, []*anilist.AnimeSchedule_Upcoming_Nodes{newUpcomingScheduleNode(1_700_000_000, 1, 60)}),
	}}}
	require.Empty(t, anime.GetScheduleItems(schedule, collection))
}

// GetScheduleItems merges every part of the schedule, keeps one item per media, episode and
// time, and fills each item from the list entry.
func TestCharGetScheduleItemsFields(t *testing.T) {
	show := charMedia(9703, "Show", withEpisodes(12), withUserPreferred("Show Preferred"))
	movie := charMedia(9704, "Film", withFormat(anilist.MediaFormatMovie), withEpisodes(1))
	notInList := charMedia(9705, "Not In List")
	extension := charMedia(customsource.GenerateMediaId(1, 7), "Extension")
	collection := charCollection(
		charEntry{media: show, status: anilist.MediaListStatusCurrent},
		charEntry{media: movie, status: anilist.MediaListStatusPlanning},
		charEntry{media: extension, status: anilist.MediaListStatusCurrent},
	)
	schedule := &anilist.AnimeAiringSchedule{
		Ongoing: &anilist.AnimeAiringSchedule_Ongoing{Media: []*anilist.AnimeSchedule{
			newAnimeSchedule(show.ID,
				[]*anilist.AnimeSchedule_Previous_Nodes{newPreviousScheduleNode(1_700_000_000, 11, -60)},
				[]*anilist.AnimeSchedule_Upcoming_Nodes{newUpcomingScheduleNode(1_700_086_400, 12, 86400)}),
			newAnimeSchedule(notInList.ID, nil, []*anilist.AnimeSchedule_Upcoming_Nodes{newUpcomingScheduleNode(1_700_000_000, 1, 1)}),
			newAnimeSchedule(extension.ID, nil, []*anilist.AnimeSchedule_Upcoming_Nodes{newUpcomingScheduleNode(1_700_000_000, 1, 1)}),
		}},
		Preceding: &anilist.AnimeAiringSchedule_Preceding{Media: []*anilist.AnimeSchedule{
			newAnimeSchedule(show.ID, []*anilist.AnimeSchedule_Previous_Nodes{newPreviousScheduleNode(1_700_000_000, 11, -60)}, nil),
		}},
		UpcomingNext: &anilist.AnimeAiringSchedule_UpcomingNext{Media: []*anilist.AnimeSchedule{
			newAnimeSchedule(movie.ID, nil, []*anilist.AnimeSchedule_Upcoming_Nodes{newUpcomingScheduleNode(1_700_200_000, 1, 200000)}),
		}},
	}

	items := anime.GetScheduleItems(schedule, collection)
	// Order: the parts in a fixed order (ongoing, ongoing next, preceding, upcoming, upcoming
	// next), previous nodes before upcoming ones; duplicates dropped.
	require.Len(t, items, 3)
	require.Equal(t, []int{11, 12, 1}, []int{items[0].EpisodeNumber, items[1].EpisodeNumber, items[2].EpisodeNumber})

	ep11 := items[0]
	require.Equal(t, show.ID, ep11.MediaId)
	require.Equal(t, "Show Preferred", ep11.Title)
	require.Equal(t, time.Unix(1_700_000_000, 0).UTC(), ep11.DateTime)
	require.Equal(t, "22:13", ep11.Time, "UTC hour and minute")
	require.Equal(t, show.GetCoverImageSafe(), ep11.Image)
	require.False(t, ep11.IsMovie)
	require.False(t, ep11.IsSeasonFinale)
	require.True(t, items[1].IsSeasonFinale, "episode 12 of 12")
	require.True(t, items[2].IsMovie)
	require.True(t, items[2].IsSeasonFinale, "episode 1 of 1")

	require.Empty(t, anime.GetScheduleItems(nil, collection))
	require.Empty(t, anime.GetScheduleItems(schedule, &anilist.AnimeCollection{}))
}

// The schedule cache is kept per profile (0 is the default profile).
func TestCharScheduleCache(t *testing.T) {
	anime.ClearScheduleCache()
	t.Cleanup(anime.ClearScheduleCache)

	_, ok := anime.GetScheduleCache()
	require.False(t, ok)
	items := []*anime.ScheduleItem{{MediaId: 1}}
	anime.SetScheduleCache(items)
	got, ok := anime.GetScheduleCacheFor(0)
	require.True(t, ok)
	require.Equal(t, items, got)
	_, ok = anime.GetScheduleCacheFor(2)
	require.False(t, ok)
	anime.SetScheduleCacheFor(2, nil)
	got, ok = anime.GetScheduleCacheFor(2)
	require.True(t, ok, "a nil list is cached too")
	require.Nil(t, got)
	anime.ClearScheduleCache()
	_, ok = anime.GetScheduleCache()
	require.False(t, ok)
}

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

// NewNormalizedMedia and its helpers (used by the scanner and the torrent analyzer).
func TestCharNormalizedMedia(t *testing.T) {
	year, month, day := 2020, 1, 2
	native := "ネイティブ"
	syn1, syn2 := "Show Season 2", "Another Name"
	media := charMedia(9801, "Show 2nd Season", withEpisodes(10), withNextAiring(4, 1_700_000_000, 60), withUserPreferred("Preferred"))
	media.Title.Native = &native
	media.Synonyms = []*string{&syn1, &syn2}
	media.StartDate = &anilist.BaseAnime_StartDate{Year: &year, Month: &month, Day: &day}

	n := anime.NewNormalizedMedia(media)
	require.Equal(t, media.ID, n.ID)
	require.Equal(t, "Preferred", n.GetTitleSafe())
	require.True(t, n.HasEnglishTitle())
	require.True(t, n.HasRomajiTitle())
	require.True(t, n.HasSynonyms())
	require.Len(t, n.GetAllTitles(), 6, "romaji, english, native, preferred, then the synonyms")
	require.Equal(t, 3, n.GetCurrentEpisodeCount(), "next airing episode 4")
	require.Equal(t, 10, n.GetTotalEpisodeCount())
	require.Equal(t, 2, n.GetPossibleSeasonNumber())
	require.Equal(t, &year, n.StartDate.Year)
	require.Equal(t, 4, n.NextAiringEpisode.Episode)

	empty := anime.NewNormalizedMediaFromOfflineDB(1, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	require.Empty(t, empty.GetTitleSafe())
	require.Empty(t, empty.GetAllTitles())
	require.False(t, empty.HasSynonyms())
	require.Equal(t, -1, empty.GetCurrentEpisodeCount())
	require.Equal(t, -1, empty.GetTotalEpisodeCount())
	require.Equal(t, -1, empty.GetPossibleSeasonNumber())
	var nilMedia *anime.NormalizedMedia
	require.Equal(t, -1, nilMedia.GetPossibleSeasonNumber())

	cache := anime.NewNormalizedMediaCache()
	cache.Set(1, n)
	got, ok := cache.Get(1)
	require.True(t, ok)
	require.Same(t, n, got)
}

// countingAnilistClient counts CompleteAnimeByID calls and answers from the given media.
type countingAnilistClient struct {
	anilist.AnilistClient
	calls atomic.Int32
	media *anilist.CompleteAnime
	err   error
}

func (c *countingAnilistClient) CompleteAnimeByID(_ context.Context, _ *int, _ ...clientv2.RequestInterceptor) (*anilist.CompleteAnimeByID, error) {
	c.calls.Add(1)
	if c.err != nil {
		return nil, c.err
	}
	return &anilist.CompleteAnimeByID{Media: c.media}, nil
}

// FetchNormalizedMedia fills a media from the offline database with AniList data.
func TestCharFetchNormalizedMedia(t *testing.T) {
	title := "Fetched Title"
	episodes := 24
	complete := &anilist.CompleteAnime{ID: 9802, Title: &anilist.CompleteAnime_Title{English: &title}, Episodes: &episodes}
	client := &countingAnilistClient{media: complete}
	rl := limiter.NewLimiter(time.Millisecond, 100)

	m := anime.NewNormalizedMediaFromOfflineDB(9802, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	require.NoError(t, anime.FetchNormalizedMedia(client, rl, nil, m))
	require.Equal(t, int32(1), client.calls.Load())
	require.Equal(t, "Fetched Title", m.GetTitleSafe())
	require.Equal(t, 24, m.GetTotalEpisodeCount())

	// Already fetched: no new call.
	require.NoError(t, anime.FetchNormalizedMedia(client, rl, nil, m))
	require.Equal(t, int32(1), client.calls.Load())

	// Odd: a cache hit fills the media but AniList is still called, and the cache is set again.
	cache := anilistapi.NewCompleteAnimeCache()
	cache.Set(9802, complete)
	m = anime.NewNormalizedMediaFromOfflineDB(9802, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	require.NoError(t, anime.FetchNormalizedMedia(client, rl, cache, m))
	require.Equal(t, int32(2), client.calls.Load())

	// The AniList error comes back, and the media stays as it was.
	failing := &countingAnilistClient{err: errors.New("boom")}
	m = anime.NewNormalizedMediaFromOfflineDB(9803, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	require.EqualError(t, anime.FetchNormalizedMedia(failing, rl, nil, m), "boom")
	require.Empty(t, m.GetTitleSafe())

	// No client or no media: nothing to do.
	require.NoError(t, anime.FetchNormalizedMedia(nil, rl, nil, m))
	require.NoError(t, anime.FetchNormalizedMedia(client, rl, nil, nil))
}

// FetchMediaTree asks AniList for the complete media first; its error comes back as is.
func TestCharNormalizedMediaFetchMediaTree(t *testing.T) {
	client := &countingAnilistClient{err: errors.New("tree boom")}
	rl := limiter.NewLimiter(time.Millisecond, 100)
	m := anime.NewNormalizedMediaFromOfflineDB(9804, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	err := m.FetchMediaTree(anilistapi.FetchMediaTreeAll, client, rl, anilistapi.NewCompleteAnimeRelationTree(), anilistapi.NewCompleteAnimeCache())
	require.EqualError(t, err, "tree boom")
	require.Equal(t, int32(1), client.calls.Load())

	var nilMedia *anime.NormalizedMedia
	require.NoError(t, nilMedia.FetchMediaTree(anilistapi.FetchMediaTreeAll, client, rl, nil, nil))
	require.Equal(t, int32(1), client.calls.Load())
}

// WaitsForLanguage: only the "wait" choice waits; a nil profile doesn't.
func TestCharAutoSelectProfileWaitsForLanguage(t *testing.T) {
	var nilProfile *anime.AutoSelectProfile
	require.False(t, nilProfile.WaitsForLanguage())
	require.False(t, (&anime.AutoSelectProfile{}).WaitsForLanguage())
	require.False(t, (&anime.AutoSelectProfile{UncachedLanguage: anime.AutoSelectUncachedLanguageInstant}).WaitsForLanguage())
	require.True(t, (&anime.AutoSelectProfile{UncachedLanguage: anime.AutoSelectUncachedLanguageWait}).WaitsForLanguage())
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
