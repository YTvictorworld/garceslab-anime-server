package anilist

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func collectionEntry(id int, mediaID int) *AnimeCollection_MediaListCollection_Lists_Entries {
	return &AnimeCollection_MediaListCollection_Lists_Entries{ID: id, Media: &BaseAnime{ID: mediaID}}
}

// TestCharAnimeCollectionHelpers locks the lookups on an anime collection.
func TestCharAnimeCollectionHelpers(t *testing.T) {
	c := &AnimeCollection{MediaListCollection: &AnimeCollection_MediaListCollection{
		Lists: []*AnimeCollection_MediaListCollection_Lists{
			{Status: new(MediaListStatusCurrent), Entries: []*AnimeCollection_MediaListCollection_Lists_Entries{collectionEntry(1, 21), collectionEntry(2, 22)}},
			{Status: new(MediaListStatusPlanning)}, // empty list
			{Status: nil, Entries: []*AnimeCollection_MediaListCollection_Lists_Entries{collectionEntry(3, 21)}}, // custom list, same anime
		},
	}}

	// The search goes on after a match: the entry of the LAST list that has the anime wins.
	entry, ok := c.GetListEntryFromAnimeId(21)
	require.True(t, ok)
	assert.Equal(t, 3, entry.ID)
	_, ok = c.GetListEntryFromAnimeId(99)
	assert.False(t, ok)

	// FindAnime returns the first match.
	media, ok := c.FindAnime(21)
	require.True(t, ok)
	assert.Same(t, c.MediaListCollection.Lists[0].Entries[0].Media, media)
	_, ok = c.FindAnime(99)
	assert.False(t, ok)

	// Each anime once, in list order.
	all := c.GetAllAnime()
	require.Len(t, all, 2)
	assert.Equal(t, 21, all[0].ID)
	assert.Equal(t, 22, all[1].ID)

	// nil collections and collections without MediaListCollection: lookups find nothing and
	// GetAllAnime returns an empty list (regression test for #193: FindAnime and GetAllAnime
	// panicked without MediaListCollection).
	var nilColl *AnimeCollection
	_, ok = nilColl.GetListEntryFromAnimeId(1)
	assert.False(t, ok)
	_, ok = nilColl.FindAnime(1)
	assert.False(t, ok)
	assert.Empty(t, nilColl.GetAllAnime())
	empty := &AnimeCollection{}
	_, ok = empty.GetListEntryFromAnimeId(1)
	assert.False(t, ok)
	_, ok = empty.FindAnime(1)
	assert.False(t, ok)
	assert.NotPanics(t, func() { assert.Empty(t, empty.GetAllAnime()) })
	assert.NotNil(t, empty.GetAllAnime())

	// AddEntryToList: into the list with that status, or a new list at the end.
	c.MediaListCollection.AddEntryToList(collectionEntry(4, 24), MediaListStatusPlanning)
	assert.Equal(t, 24, c.MediaListCollection.Lists[1].Entries[0].Media.ID)
	c.MediaListCollection.AddEntryToList(collectionEntry(5, 25), MediaListStatusDropped)
	require.Len(t, c.MediaListCollection.Lists, 4)
	assert.Equal(t, MediaListStatusDropped, *c.MediaListCollection.Lists[3].Status)
	c.MediaListCollection.AddEntryToList(nil, MediaListStatusDropped)
	assert.Len(t, c.MediaListCollection.Lists[3].Entries, 1)
	(&AnimeCollection_MediaListCollection{}).AddEntryToList(collectionEntry(6, 26), MediaListStatusPaused)

	// Copy and CopyT are deep copies (through JSON).
	cp := c.Copy()
	require.NotNil(t, cp)
	cp.MediaListCollection.Lists[0].Entries[0].Media.ID = 999
	assert.Equal(t, 21, c.MediaListCollection.Lists[0].Entries[0].Media.ID)
	assert.Nil(t, nilColl.Copy())
	listCopy := c.MediaListCollection.Lists[0].CopyT()
	listCopy.Entries[0].ID = 999
	assert.Equal(t, 1, c.MediaListCollection.Lists[0].Entries[0].ID)
	var nilList *AnimeList
	assert.Nil(t, nilList.CopyT())
}

func TestCharAnimeCollectionWithRelationsHelpers(t *testing.T) {
	e := func(id, mediaID int) *AnimeCollectionWithRelations_MediaListCollection_Lists_Entries {
		return &AnimeCollectionWithRelations_MediaListCollection_Lists_Entries{ID: id, Media: &CompleteAnime{ID: mediaID}}
	}
	c := &AnimeCollectionWithRelations{MediaListCollection: &AnimeCollectionWithRelations_MediaListCollection{
		Lists: []*AnimeCollectionWithRelations_MediaListCollection_Lists{
			{Entries: []*AnimeCollectionWithRelations_MediaListCollection_Lists_Entries{e(1, 21), e(2, 22)}},
			{},
			{Entries: []*AnimeCollectionWithRelations_MediaListCollection_Lists_Entries{e(3, 21)}},
		},
	}}
	entry, ok := c.GetListEntryFromMediaId(21)
	require.True(t, ok)
	assert.Equal(t, 3, entry.ID, "last match wins")
	_, ok = c.GetListEntryFromMediaId(99)
	assert.False(t, ok)
	media, ok := c.FindAnime(21)
	require.True(t, ok)
	assert.Same(t, c.MediaListCollection.Lists[0].Entries[0].Media, media)
	_, ok = c.FindAnime(99)
	assert.False(t, ok)
	assert.Len(t, c.GetAllAnime(), 2)

	var nilColl *AnimeCollectionWithRelations
	_, ok = nilColl.GetListEntryFromMediaId(1)
	assert.False(t, ok)
	// Regression test for #193: these two panicked on a nil collection (and without
	// MediaListCollection); now nil-safe like AnimeCollection's.
	_, ok = nilColl.FindAnime(1)
	assert.False(t, ok)
	assert.NotPanics(t, func() { assert.Empty(t, nilColl.GetAllAnime()) })
	assert.NotNil(t, nilColl.GetAllAnime())
	empty := &AnimeCollectionWithRelations{}
	_, ok = empty.FindAnime(1)
	assert.False(t, ok)
	assert.Empty(t, empty.GetAllAnime())
}

func TestCharMangaCollectionHelpers(t *testing.T) {
	e := func(id, mediaID int) *MangaCollection_MediaListCollection_Lists_Entries {
		return &MangaCollection_MediaListCollection_Lists_Entries{ID: id, Media: &BaseManga{ID: mediaID}}
	}
	c := &MangaCollection{MediaListCollection: &MangaCollection_MediaListCollection{
		Lists: []*MangaCollection_MediaListCollection_Lists{
			{Entries: []*MangaCollection_MediaListCollection_Lists_Entries{e(1, 30)}},
			{},
			{Entries: []*MangaCollection_MediaListCollection_Lists_Entries{e(2, 30)}},
		},
	}}
	entry, ok := c.GetListEntryFromMangaId(30)
	require.True(t, ok)
	assert.Equal(t, 2, entry.ID, "last match wins")
	_, ok = c.GetListEntryFromMangaId(99)
	assert.False(t, ok)
	var nilColl *MangaCollection
	_, ok = nilColl.GetListEntryFromMangaId(1)
	assert.False(t, ok)

	assert.Equal(t, 0, (&MangaListEntry{}).GetRepeatSafe())
	assert.Equal(t, 2, (&MangaListEntry{Repeat: new(2)}).GetRepeatSafe())
}

// TestCharFuzzyDates: a date without a year is "", and a missing month or day is the first
// (January, the 1st). Regression test for #189: they were 0, which time.Date rolls back (2020
// with no month and no day became 2019-11-30, March 2024 became 2024-02-29).
func TestCharFuzzyDates(t *testing.T) {
	assert.Equal(t, "", FuzzyDateToString(nil))
	assert.Equal(t, "", FuzzyDateToString(&BaseAnime_StartDate{}))
	assert.Equal(t, "", FuzzyDateToString(&BaseAnime_StartDate{Year: new(0), Month: new(3)}))
	assert.Equal(t, "2024-03-05T00:00:00Z", FuzzyDateToString(&BaseAnime_StartDate{Year: new(2024), Month: new(3), Day: new(5)}))
	assert.Equal(t, "2020-01-01T00:00:00Z", FuzzyDateToString(&BaseAnime_StartDate{Year: new(2020)}))
	assert.Equal(t, "2024-03-01T00:00:00Z", FuzzyDateToString(&BaseAnime_StartDate{Year: new(2024), Month: new(3)}))
	assert.Equal(t, "2024-01-05T00:00:00Z", FuzzyDateToString(&BaseAnime_StartDate{Year: new(2024), Day: new(5)}))
	assert.Equal(t, "2024-03-01T00:00:00Z", FuzzyDateToString(&BaseAnime_StartDate{Year: new(2024), Month: new(3), Day: new(0)}), "a day 0 is a missing day")
	assert.Equal(t, "2020-01-01T00:00:00Z", ToEntryStartDate(&AnimeCollection_MediaListCollection_Lists_Entries_StartedAt{Year: new(2020)}))
	assert.Equal(t, "2024-03-01T00:00:00Z", ToEntryCompletionDate(&AnimeCollection_MediaListCollection_Lists_Entries_CompletedAt{Year: new(2024), Month: new(3)}))

	assert.Equal(t, "", ToEntryStartDate(nil))
	assert.Equal(t, "2024-01-02T00:00:00Z", ToEntryStartDate(&AnimeCollection_MediaListCollection_Lists_Entries_StartedAt{Year: new(2024), Month: new(1), Day: new(2)}))
	assert.Equal(t, "", ToEntryCompletionDate(nil))
	assert.Equal(t, "2024-12-31T00:00:00Z", ToEntryCompletionDate(&AnimeCollection_MediaListCollection_Lists_Entries_CompletedAt{Year: new(2024), Month: new(12), Day: new(31)}))
}

// TestCharSeasonInfo locks the season of each month and the previous/next season, across
// the year change (December is winter of the same year, so the next season of December is
// spring of the next year).
func TestCharSeasonInfo(t *testing.T) {
	at := func(year int, month time.Month) time.Time { return time.Date(year, month, 15, 12, 0, 0, 0, time.UTC) }
	tests := []struct {
		month                 time.Month
		current, prev, next   MediaSeason
		curYear, prevY, nextY int
	}{
		{time.January, MediaSeasonWinter, MediaSeasonFall, MediaSeasonSpring, 2025, 2024, 2025},
		{time.February, MediaSeasonWinter, MediaSeasonFall, MediaSeasonSpring, 2025, 2024, 2025},
		{time.March, MediaSeasonSpring, MediaSeasonWinter, MediaSeasonSummer, 2025, 2024, 2025},
		{time.May, MediaSeasonSpring, MediaSeasonWinter, MediaSeasonSummer, 2025, 2025, 2025},
		{time.June, MediaSeasonSummer, MediaSeasonSpring, MediaSeasonFall, 2025, 2025, 2025},
		{time.September, MediaSeasonFall, MediaSeasonSummer, MediaSeasonWinter, 2025, 2025, 2025},
		{time.October, MediaSeasonFall, MediaSeasonSummer, MediaSeasonWinter, 2025, 2025, 2026},
		{time.December, MediaSeasonWinter, MediaSeasonFall, MediaSeasonSpring, 2025, 2025, 2026},
	}
	for _, tt := range tests {
		now := at(2025, tt.month)
		s, y := GetSeasonInfo(now, GetSeasonKindCurrent)
		assert.Equal(t, tt.current, s, tt.month.String())
		assert.Equal(t, tt.curYear, y, tt.month.String())
		s, y = GetSeasonInfo(now, GetSeasonKindPrevious)
		assert.Equal(t, tt.prev, s, "previous of "+tt.month.String())
		assert.Equal(t, tt.prevY, y, "previous of "+tt.month.String())
		s, y = GetSeasonInfo(now, GetSeasonKindNext)
		assert.Equal(t, tt.next, s, "next of "+tt.month.String())
		assert.Equal(t, tt.nextY, y, "next of "+tt.month.String())
	}
}

func TestCharFromListAll(t *testing.T) {
	assert.Nil(t, FromListAnimeAll(nil))
	assert.Equal(t, &ListAnime{}, FromListAnimeAll(&ListAnimeAll{}))
	la := FromListAnimeAll(&ListAnimeAll{Page: &ListAnimeAll_Page{Media: []*BaseAnime{{ID: 1}}}})
	assert.Equal(t, 1, la.Page.Media[0].ID)
	assert.NotNil(t, la.Page.PageInfo, "page info is always set, with nil fields")
	assert.Nil(t, la.Page.PageInfo.Total)

	assert.Nil(t, FromListMangaAll(nil))
	assert.Equal(t, &ListManga{}, FromListMangaAll(&ListMangaAll{}))
	lm := FromListMangaAll(&ListMangaAll{Page: &ListMangaAll_Page{
		PageInfo: &ListMangaAll_Page_PageInfo{Total: new(9), CurrentPage: new(1), LastPage: new(3), PerPage: new(3), HasNextPage: new(true)},
	}})
	assert.Equal(t, 9, *lm.Page.PageInfo.Total)
	assert.True(t, *lm.Page.PageInfo.HasNextPage)
}

func TestCharMediaTagMaps(t *testing.T) {
	assert.Empty(t, MediaTagMapFromAnimeCollectionTags(nil))
	assert.Empty(t, MediaTagMapFromAnimeCollectionTags(&AnimeCollectionTags{}))
	anime := MediaTagMapFromAnimeCollectionTags(&AnimeCollectionTags{MediaListCollection: &AnimeCollectionTags_MediaListCollection{
		Lists: []*AnimeCollectionTags_MediaListCollection_Lists{
			nil,
			{Entries: []*AnimeCollectionTags_MediaListCollection_Lists_Entries{
				nil,
				{Media: nil},
				{Media: &AnimeCollectionTags_MediaListCollection_Lists_Entries_Media{ID: 21, Tags: []*AnimeCollectionTags_MediaListCollection_Lists_Entries_Media_Tags{
					{Name: "Isekai"}, nil, {Name: ""}, {Name: "Isekai"}, {Name: "Magic"},
				}}},
			}},
			// The same anime in another list: its tags are added once.
			{Entries: []*AnimeCollectionTags_MediaListCollection_Lists_Entries{
				{Media: &AnimeCollectionTags_MediaListCollection_Lists_Entries_Media{ID: 21, Tags: []*AnimeCollectionTags_MediaListCollection_Lists_Entries_Media_Tags{{Name: "Magic"}, {Name: "Comedy"}}}},
			}},
		},
	}})
	assert.Equal(t, MediaTagMap{21: {"Isekai", "Magic", "Comedy"}}, anime)

	assert.Empty(t, MediaTagMapFromMangaCollectionTags(nil))
	manga := MediaTagMapFromMangaCollectionTags(&MangaCollectionTags{MediaListCollection: &MangaCollectionTags_MediaListCollection{
		Lists: []*MangaCollectionTags_MediaListCollection_Lists{nil, {Entries: []*MangaCollectionTags_MediaListCollection_Lists_Entries{
			nil, {Media: &MangaCollectionTags_MediaListCollection_Lists_Entries_Media{ID: 30, Tags: []*MangaCollectionTags_MediaListCollection_Lists_Entries_Media_Tags{nil, {Name: "Drama"}, {Name: "Drama"}}}},
		}}},
	}})
	assert.Equal(t, MediaTagMap{30: {"Drama"}}, manga)
}

// TestCharBaseAnimeHelpers locks the title, image, episode and season helpers of BaseAnime.
func TestCharBaseAnimeHelpers(t *testing.T) {
	full := &BaseAnime{
		ID:          21,
		Title:       &BaseAnime_Title{English: new("English"), Romaji: new("Romaji"), UserPreferred: new("Preferred")},
		CoverImage:  &BaseAnime_CoverImage{ExtraLarge: new("xl"), Large: new("l")},
		BannerImage: new("banner"),
		Synonyms:    []*string{new("Show Season 2"), new("Show 2nd Season"), new("Alt Name")},
		StartDate:   &BaseAnime_StartDate{Year: new(2020)},
		Format:      new(MediaFormatMovie),
		Status:      new(MediaStatusFinished),
		Episodes:    new(1),
	}
	assert.Equal(t, "English", full.GetTitleSafe())
	assert.Equal(t, "English", full.GetEnglishTitleSafe())
	assert.Equal(t, "Romaji", full.GetRomajiTitleSafe())
	assert.Equal(t, "Preferred", full.GetPreferredTitle())
	assert.Equal(t, "xl", full.GetCoverImageSafe())
	assert.Equal(t, "banner", full.GetBannerImageSafe())
	assert.True(t, full.IsMovieOrSingleEpisode())
	assert.True(t, full.IsMovie())
	assert.True(t, full.IsFinished())
	assert.Equal(t, 2020, full.GetStartYearSafe())
	assert.Equal(t, []string{"Show Season 2", "Show 2nd Season", "Alt Name"}, full.GetSynonymsDeref())
	assert.Equal(t, []string{"Show Season 2", "Show 2nd Season"}, full.GetSynonymsContainingSeason())
	assert.Equal(t, []string{"Romaji", "English", "Show Season 2", "Show 2nd Season"}, full.GetAllTitlesDeref())
	assert.Len(t, full.GetAllTitles(), 4)
	assert.Equal(t, []string{"Romaji", "English"}, full.GetMainTitlesDeref())
	assert.Len(t, full.GetMainTitles(), 2)
	assert.Equal(t, 2, full.GetPossibleSeasonNumber())

	// Fallbacks: BaseAnime's "safe" titles fall back to "" (CompleteAnime and BaseManga use "N/A").
	romajiOnly := &BaseAnime{Title: &BaseAnime_Title{Romaji: new("Romaji")}, CoverImage: &BaseAnime_CoverImage{Large: new("l")}}
	assert.Equal(t, "Romaji", romajiOnly.GetTitleSafe())
	assert.Equal(t, "", romajiOnly.GetEnglishTitleSafe())
	assert.Equal(t, "Romaji", romajiOnly.GetPreferredTitle())
	assert.Equal(t, "l", romajiOnly.GetCoverImageSafe())
	assert.Equal(t, "l", romajiOnly.GetBannerImageSafe(), "no banner: the cover")
	englishOnly := &BaseAnime{Title: &BaseAnime_Title{English: new("English")}, BannerImage: new("banner")}
	assert.Equal(t, "English", englishOnly.GetRomajiTitleSafe())
	assert.Equal(t, "banner", englishOnly.GetCoverImageSafe(), "no cover: the banner")
	noTitle := &BaseAnime{Title: &BaseAnime_Title{}}
	assert.Equal(t, "", noTitle.GetTitleSafe())
	assert.Equal(t, "", noTitle.GetRomajiTitleSafe())
	assert.Equal(t, "", noTitle.GetCoverImageSafe())
	assert.Nil(t, noTitle.GetSynonymsDeref())
	assert.Nil(t, noTitle.GetSynonymsContainingSeason())
	assert.Equal(t, -1, noTitle.GetPossibleSeasonNumber())
	assert.Equal(t, 0, noTitle.GetStartYearSafe())
	assert.False(t, noTitle.IsMovie())
	assert.False(t, noTitle.IsFinished())
	assert.False(t, noTitle.IsMovieOrSingleEpisode())

	// A single synonym is never added to the titles, even with a season in it.
	oneSynonym := &BaseAnime{Title: &BaseAnime_Title{Romaji: new("R")}, Synonyms: []*string{new("Show Season 2")}}
	assert.Equal(t, []string{"R"}, oneSynonym.GetAllTitlesDeref())

	// Without a Title (or a nil media) the title helpers return no titles. Regression test
	// for #193: the ones that read m.Title directly panicked.
	bare := &BaseAnime{}
	assert.Empty(t, bare.GetAllTitles())
	assert.Empty(t, bare.GetAllTitlesDeref())
	assert.Empty(t, bare.GetMainTitles())
	assert.Empty(t, bare.GetMainTitlesDeref())
	assert.False(t, bare.HasEnglishTitle())
	assert.False(t, bare.HasRomajiTitle())
	assert.Equal(t, "", bare.GetTitleSafe())
	var nilAnime *BaseAnime
	assert.False(t, nilAnime.IsMovie())
	assert.False(t, nilAnime.IsFinished())
	assert.False(t, nilAnime.IsMovieOrSingleEpisode())
	assert.Equal(t, 0, nilAnime.GetStartYearSafe())
	assert.Equal(t, -1, nilAnime.GetPossibleSeasonNumber())
	// Regression test for #193: the episode counts panicked on a nil media; -1 is "unknown".
	assert.Equal(t, -1, nilAnime.GetCurrentEpisodeCount())
	assert.Nil(t, nilAnime.GetCurrentEpisodeCountOrNil())
	assert.Equal(t, -1, nilAnime.GetTotalEpisodeCount())
	assert.Nil(t, nilAnime.GetTotalEpisodeCountOrNil())
	assert.Empty(t, nilAnime.GetAllTitles())
	assert.Empty(t, nilAnime.GetMainTitlesDeref())
	assert.False(t, nilAnime.HasSynonyms())
	assert.Nil(t, nilAnime.ToCompleteAnime())

	// Episode counts: -1 when unknown; an airing anime's current count is the next episode - 1.
	assert.Equal(t, -1, bare.GetCurrentEpisodeCount())
	assert.Nil(t, bare.GetCurrentEpisodeCountOrNil())
	assert.Equal(t, -1, bare.GetTotalEpisodeCount())
	assert.Nil(t, bare.GetTotalEpisodeCountOrNil())
	airing := &BaseAnime{Episodes: new(24), NextAiringEpisode: &BaseAnime_NextAiringEpisode{Episode: 5}}
	assert.Equal(t, 4, airing.GetCurrentEpisodeCount())
	assert.Equal(t, 4, *airing.GetCurrentEpisodeCountOrNil())
	assert.Equal(t, 24, airing.GetTotalEpisodeCount())
	assert.Equal(t, 24, *airing.GetTotalEpisodeCountOrNil())
	zeroNext := &BaseAnime{Episodes: new(12), NextAiringEpisode: &BaseAnime_NextAiringEpisode{Episode: 0}}
	assert.Equal(t, 12, zeroNext.GetCurrentEpisodeCount(), "a next episode 0 is ignored")

	// Season number from titles only (synonyms must exist, but may have no season).
	englishSeason := &BaseAnime{Title: &BaseAnime_Title{English: new("Show Season 3")}, Synonyms: []*string{new("Alt")}}
	assert.Equal(t, 3, englishSeason.GetPossibleSeasonNumber())
}

func TestCharCompleteAnimeHelpers(t *testing.T) {
	m := &CompleteAnime{
		ID:          21,
		Title:       &CompleteAnime_Title{English: new("English"), Romaji: new("Romaji")},
		CoverImage:  &CompleteAnime_CoverImage{Large: new("l")},
		Synonyms:    []*string{new("Show Season 2"), new("Alt")},
		Episodes:    new(1),
		Format:      new(MediaFormatTv),
		Status:      new(MediaStatusReleasing),
		BannerImage: nil,
		Relations: &CompleteAnime_Relations{Edges: []*CompleteAnime_Relations_Edges{
			{RelationType: new(MediaRelationSideStory), Node: &BaseAnime{ID: 30, Format: new(MediaFormatTv)}},
			{RelationType: new(MediaRelationSequel), Node: &BaseAnime{ID: 31, Format: new(MediaFormatMovie)}},
			{RelationType: new(MediaRelationSequel), Node: &BaseAnime{ID: 32, Format: new(MediaFormatTv)}},
			{RelationType: new(MediaRelationPrequel), Node: &BaseAnime{ID: 33}},
			{RelationType: new(MediaRelationPrequel)},
		}},
	}
	assert.Equal(t, "English", m.GetTitleSafe())
	assert.Equal(t, "Romaji", m.GetRomajiTitleSafe())
	assert.Equal(t, "English", m.GetPreferredTitle())
	assert.Equal(t, "l", m.GetCoverImageSafe())
	assert.Equal(t, "l", m.GetBannerImageSafe())
	assert.True(t, m.IsMovieOrSingleEpisode())
	assert.False(t, m.IsMovie())
	assert.False(t, m.IsFinished())
	assert.Equal(t, []string{"Romaji", "English", "Show Season 2"}, m.GetAllTitlesDeref())
	assert.Len(t, m.GetAllTitles(), 3)
	assert.Equal(t, 2, m.GetPossibleSeasonNumber())
	assert.Equal(t, 1, m.GetCurrentEpisodeCount())
	assert.Equal(t, 1, m.GetTotalEpisodeCount())

	none := &CompleteAnime{Title: &CompleteAnime_Title{}}
	assert.Equal(t, "N/A", none.GetTitleSafe())
	assert.Equal(t, "N/A", none.GetRomajiTitleSafe())
	assert.Equal(t, "", none.GetCoverImageSafe())
	assert.Equal(t, -1, none.GetCurrentEpisodeCount())
	assert.Equal(t, -1, none.GetPossibleSeasonNumber())
	// Regression test for #193: without a Title, or nil, no titles and an unknown (-1) count
	// instead of a panic.
	noTitle := &CompleteAnime{}
	assert.Empty(t, noTitle.GetAllTitles())
	assert.Empty(t, noTitle.GetAllTitlesDeref())
	assert.False(t, noTitle.HasEnglishTitle())
	assert.False(t, noTitle.HasRomajiTitle())
	var nilAnime *CompleteAnime
	assert.Empty(t, nilAnime.GetAllTitles())
	assert.Equal(t, -1, nilAnime.GetCurrentEpisodeCount())
	assert.Equal(t, -1, nilAnime.GetTotalEpisodeCount())
	assert.False(t, nilAnime.IsMovie())
	assert.False(t, nilAnime.IsFinished())
	assert.False(t, nilAnime.IsMovieOrSingleEpisode())
	assert.Nil(t, nilAnime.ToBaseAnime())

	// FindEdge: the first edge with that relation whose node has one of the formats.
	edge, ok := m.FindEdge("SEQUEL", EdgeNarrowFormats())
	require.True(t, ok)
	assert.Equal(t, 32, edge.ID)
	edge, ok = m.FindEdge("SEQUEL", EdgeBroaderFormats())
	require.True(t, ok)
	assert.Equal(t, 31, edge.ID)
	_, ok = m.FindEdge("ADAPTATION", EdgeBroaderFormats())
	assert.False(t, ok)
	_, ok = none.FindEdge("SEQUEL", EdgeBroaderFormats())
	assert.False(t, ok)

	edges := m.Relations.Edges
	assert.True(t, edges[1].IsBroadRelationFormat())
	assert.False(t, edges[1].IsNarrowRelationFormat())
	assert.True(t, edges[2].IsNarrowRelationFormat())
	assert.False(t, edges[3].IsBroadRelationFormat(), "no format")
	assert.False(t, edges[3].IsNarrowRelationFormat())
	assert.False(t, edges[4].IsBroadRelationFormat(), "no node")
	assert.False(t, edges[4].IsNarrowRelationFormat())
}

// TestCharAnimeConversions: BaseAnime <-> CompleteAnime keep every shared field;
// ToCompleteAnime gives an empty (not nil) relation list.
func TestCharAnimeConversions(t *testing.T) {
	base := &BaseAnime{
		ID: 21, IDMal: new(5), SiteURL: new("https://anilist.co/anime/21"), Format: new(MediaFormatTv), Episodes: new(12),
		Status: new(MediaStatusReleasing), Synonyms: []*string{new("Alt")}, BannerImage: new("b"), Season: new(MediaSeasonFall),
		SeasonYear: new(2024), Type: new(MediaTypeAnime), IsAdult: new(false), CountryOfOrigin: new("JP"),
		Genres: []*string{new("Action")}, Duration: new(24), Description: new("d"), MeanScore: new(80),
		Trailer:           &BaseAnime_Trailer{ID: new("t"), Site: new("youtube"), Thumbnail: new("th")},
		Title:             &BaseAnime_Title{UserPreferred: new("p"), Romaji: new("r"), English: new("e"), Native: new("n")},
		CoverImage:        &BaseAnime_CoverImage{ExtraLarge: new("xl"), Large: new("l"), Medium: new("m"), Color: new("#fff")},
		StartDate:         &BaseAnime_StartDate{Year: new(2024), Month: new(10), Day: new(1)},
		EndDate:           &BaseAnime_EndDate{Year: new(2024), Month: new(12), Day: new(20)},
		NextAiringEpisode: &BaseAnime_NextAiringEpisode{AiringAt: 100, TimeUntilAiring: 50, Episode: 6},
	}
	complete := base.ToCompleteAnime()
	require.NotNil(t, complete.Relations)
	assert.Empty(t, complete.Relations.Edges)
	assert.NotNil(t, complete.Relations.Edges)
	assert.Equal(t, base, complete.ToBaseAnime(), "the round trip keeps every field")

	// Without the optional parts, the conversions leave them nil but always set title and cover.
	minimal := (&CompleteAnime{ID: 1}).ToBaseAnime()
	assert.Nil(t, minimal.Trailer)
	assert.Nil(t, minimal.StartDate)
	assert.Nil(t, minimal.EndDate)
	assert.Nil(t, minimal.NextAiringEpisode)
	assert.Equal(t, &BaseAnime_Title{}, minimal.Title)
	assert.Equal(t, &BaseAnime_CoverImage{}, minimal.CoverImage)
	minimalC := (&BaseAnime{ID: 1}).ToCompleteAnime()
	assert.Nil(t, minimalC.Trailer)
	assert.Equal(t, &CompleteAnime_Title{}, minimalC.Title)
}

func TestCharListEntryAndMangaHelpers(t *testing.T) {
	var nilEntry *AnimeListEntry
	assert.Equal(t, 0, nilEntry.GetProgressSafe())
	assert.Equal(t, 0.0, nilEntry.GetScoreSafe())
	assert.Equal(t, 0, nilEntry.GetRepeatSafe())
	assert.Equal(t, MediaListStatus(""), nilEntry.GetStatusSafe())
	empty := &AnimeListEntry{}
	assert.Equal(t, 0, empty.GetProgressSafe())
	assert.Equal(t, 0.0, empty.GetScoreSafe())
	assert.Equal(t, 0, empty.GetRepeatSafe())
	assert.Equal(t, MediaListStatus(""), empty.GetStatusSafe())
	full := &AnimeListEntry{Progress: new(3), Score: new(8.5), Repeat: new(1), Status: new(MediaListStatusRepeating)}
	assert.Equal(t, 3, full.GetProgressSafe())
	assert.Equal(t, 8.5, full.GetScoreSafe())
	assert.Equal(t, 1, full.GetRepeatSafe())
	assert.Equal(t, MediaListStatusRepeating, full.GetStatusSafe())

	manga := &BaseManga{
		Title:      &BaseManga_Title{English: new("E"), Romaji: new("R"), UserPreferred: new("P")},
		CoverImage: &BaseManga_CoverImage{ExtraLarge: new("xl")},
		Synonyms:   []*string{new("A"), new("B")},
		StartDate:  &BaseManga_StartDate{Year: new(2001)},
	}
	assert.Equal(t, "E", manga.GetTitleSafe())
	assert.Equal(t, "R", manga.GetRomajiTitleSafe())
	assert.Equal(t, "P", manga.GetPreferredTitle())
	assert.Equal(t, "xl", manga.GetCoverImageSafe())
	assert.Equal(t, "xl", manga.GetBannerImageSafe())
	assert.Equal(t, 2001, manga.GetStartYearSafe())
	assert.Equal(t, []string{"R", "E"}, manga.GetMainTitlesDeref())
	// Unlike anime, every synonym is a title (no season filter), when there are 2 or more.
	assert.Len(t, manga.GetAllTitles(), 4)

	bare := &BaseManga{Title: &BaseManga_Title{}, BannerImage: new("b")}
	assert.Equal(t, "N/A", bare.GetTitleSafe())
	assert.Equal(t, "N/A", bare.GetRomajiTitleSafe())
	assert.Equal(t, "N/A", bare.GetPreferredTitle())
	assert.Equal(t, "b", bare.GetCoverImageSafe())
	assert.Equal(t, "b", bare.GetBannerImageSafe())
	assert.Equal(t, 0, bare.GetStartYearSafe())
	assert.Empty(t, bare.GetAllTitles())
	// Regression test for #193: without a Title, or nil, no titles instead of a panic.
	noTitle := &BaseManga{}
	assert.Empty(t, noTitle.GetAllTitles())
	assert.Empty(t, noTitle.GetMainTitlesDeref())
	assert.False(t, noTitle.HasEnglishTitle())
	assert.False(t, noTitle.HasRomajiTitle())
	var nilManga *BaseManga
	assert.Empty(t, nilManga.GetAllTitles())
	assert.False(t, nilManga.HasSynonyms())
	romaji := &BaseManga{Title: &BaseManga_Title{English: new("E")}, CoverImage: &BaseManga_CoverImage{Large: new("l")}}
	assert.Equal(t, "E", romaji.GetRomajiTitleSafe())
	assert.Equal(t, "l", romaji.GetCoverImageSafe())
	assert.Equal(t, "", (&BaseManga{}).GetCoverImageSafe())
}
