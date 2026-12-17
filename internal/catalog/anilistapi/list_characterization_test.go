package anilistapi

import (
	"errors"
	"seanime/internal/hook"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	"seanime/internal/util"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// useTestHookManager swaps the process-wide hook manager for an empty one during the test.
func useTestHookManager(t *testing.T) hook.Manager {
	t.Helper()
	prev := hook.GlobalHookManager
	hm := hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()})
	hook.SetGlobalHookManager(hm)
	t.Cleanup(func() { hook.SetGlobalHookManager(prev) })
	return hm
}

// TestCharListAnimeM locks the variables of the anime search page's query: only the
// arguments that are set are sent. The query is ListAnimeQuery: the generated ListAnime query
// with the country filter added (#188).
func TestCharListAnimeM(t *testing.T) {
	client := &customQueryRecorder{answer: decodeAnswer(t, `{"Page":{"pageInfo":{"total":1},"media":[{"id":21}]}}`)}

	res, err := ListAnimeM(client, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, testLogger(), "tok")
	require.NoError(t, err)
	assert.Equal(t, 21, res.Page.Media[0].ID)
	query, vars := client.lastRequest(t)
	assert.Empty(t, vars, "no argument: no variable")
	assert.Equal(t, []string{"tok"}, client.tokens[0])

	sort := anilist.MediaSortTrendingDesc
	status := anilist.MediaStatusReleasing
	_, err = ListAnimeM(client, new(2), new("fake"), new(20), []*anilist.MediaSort{&sort}, []*anilist.MediaStatus{&status},
		[]*string{new("Action")}, []*string{new("Isekai")}, new(70), new(anilist.MediaSeasonSummer), new(2024),
		new(anilist.MediaFormatTv), new(true), new("JP"), testLogger(), "")
	require.NoError(t, err)
	query, vars = client.lastRequest(t)
	assert.Equal(t, map[string]interface{}{
		"page":                 float64(2),
		"search":               "fake",
		"perPage":              float64(20),
		"sort":                 []interface{}{"TRENDING_DESC"},
		"status":               []interface{}{"RELEASING"},
		"genres":               []interface{}{"Action"},
		"tags":                 []interface{}{"Isekai"},
		"averageScore_greater": float64(70), // as given (manga multiplies by 10)
		"season":               "SUMMER",
		"seasonYear":           float64(2024),
		"format":               "TV",
		"isAdult":              true,
		"countryOfOrigin":      "JP",
	}, vars)
	// Regression test for #188: the query sent declares $countryOfOrigin and passes it to
	// media(...); the generated ListAnime query didn't, so AniList ignored the country. Apart
	// from that, it is the generated query (same fields, same answer type). The generated
	// document itself is unchanged (the plugins' ListAnime has no country argument).
	assert.Contains(t, query, "$isAdult: Boolean, $countryOfOrigin: CountryCode)")
	assert.Contains(t, query, "isAdult: $isAdult, countryOfOrigin: $countryOfOrigin,")
	assert.Equal(t, anilist.ListAnimeDocument, strings.NewReplacer(", $countryOfOrigin: CountryCode", "", " countryOfOrigin: $countryOfOrigin,", "").Replace(query))
	assert.NotContains(t, anilist.ListAnimeDocument, "$countryOfOrigin")

	client.err = errors.New("offline")
	_, err = ListAnimeM(client, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, testLogger(), "")
	assert.EqualError(t, err, "offline")

	client.err = nil
	client.answer = decodeAnswer(t, `{"Page":"not an object"}`)
	_, err = ListAnimeM(client, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, testLogger(), "")
	assert.Error(t, err)
}

// TestCharListMangaM: the manga search sends the minimum score multiplied by 10 and turns a
// year into a start date range (YYYY0000 to (YYYY+1)0000).
func TestCharListMangaM(t *testing.T) {
	client := &customQueryRecorder{answer: decodeAnswer(t, `{"Page":{"media":[{"id":30}]}}`)}

	res, err := ListMangaM(client, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, testLogger(), "")
	require.NoError(t, err)
	assert.Equal(t, 30, res.Page.Media[0].ID)
	query, vars := client.lastRequest(t)
	assert.Equal(t, anilist.ListMangaDocument, query)
	assert.Empty(t, vars)

	sort := anilist.MediaSortScoreDesc
	_, err = ListMangaM(client, new(1), new("fake"), new(10), []*anilist.MediaSort{&sort}, nil, []*string{new("Drama")},
		[]*string{new("Tragedy")}, new(7), new(2020), new(anilist.MediaFormatManga), new("KR"), new(false), testLogger(), "")
	require.NoError(t, err)
	_, vars = client.lastRequest(t)
	assert.Equal(t, map[string]interface{}{
		"page":                 float64(1),
		"search":               "fake",
		"perPage":              float64(10),
		"sort":                 []interface{}{"SCORE_DESC"},
		"genres":               []interface{}{"Drama"},
		"tags":                 []interface{}{"Tragedy"},
		"averageScore_greater": float64(70),
		"startDate_greater":    "20200000",
		"startDate_lesser":     "20210000",
		"format":               "MANGA",
		"countryOfOrigin":      "KR",
		"isAdult":              false,
	}, vars)
}

// TestCharListRecentAiringAnimeM: without a sort the query asks for TIME_DESC.
func TestCharListRecentAiringAnimeM(t *testing.T) {
	client := &customQueryRecorder{answer: decodeAnswer(t, `{"Page":{"airingSchedules":[{"id":1,"episode":3,"media":{"id":21}}]}}`)}

	res, err := ListRecentAiringAnimeM(client, nil, nil, nil, nil, nil, nil, nil, testLogger(), "")
	require.NoError(t, err)
	assert.Equal(t, 3, res.Page.AiringSchedules[0].Episode)
	query, vars := client.lastRequest(t)
	assert.Equal(t, ListRecentAiringAnimeQuery, query)
	assert.Equal(t, map[string]interface{}{"sort": []interface{}{"TIME_DESC"}}, vars)

	_, err = ListRecentAiringAnimeM(client, new(1), new("fake"), new(5), new(100), new(200), new(true),
		[]*anilist.AiringSort{new(anilist.AiringSortEpisode)}, testLogger(), "")
	require.NoError(t, err)
	_, vars = client.lastRequest(t)
	assert.Equal(t, map[string]interface{}{
		"page":             float64(1),
		"search":           "fake", // not declared by the query
		"perPage":          float64(5),
		"airingAt_greater": float64(100),
		"airingAt_lesser":  float64(200),
		"notYetAired":      true,
		"sort":             []interface{}{"EPISODE"},
	}, vars)
}

// TestCharListCacheKeys locks the in-memory cache keys of the anime and manga search pages.
// Enum pointers print their value (they are Stringers), and so do genres and tags. Regression
// test for #187: genres and tags ([]*string) printed as pointer addresses, so two equal searches
// with a genre or tag got different keys and were never served from that cache.
func TestCharListCacheKeys(t *testing.T) {
	assert.Equal(t, "ListAnime", ListAnimeCacheKey(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil))

	key := func(genres, tags []*string) string {
		return ListAnimeCacheKey(new(1), new("fake"), new(20), []*anilist.MediaSort{new(anilist.MediaSortTrendingDesc)}, []*anilist.MediaStatus{new(anilist.MediaStatusReleasing)},
			genres, tags, new(70), new(anilist.MediaSeasonWinter), new(2024), new(anilist.MediaFormatTv), new(false), new("JP"))
	}
	assert.Equal(t, "ListAnime_1_fake_20_[TRENDING_DESC]_[RELEASING]_70_WINTER_2024_TV_false_JP", key(nil, nil))
	assert.Equal(t, key(nil, nil), key(nil, nil), "equal searches without genres or tags share a key")

	withGenre := key([]*string{new("Action")}, []*string{new("Isekai")})
	assert.Equal(t, "ListAnime_1_fake_20_[TRENDING_DESC]_[RELEASING]_[Action]_[Isekai]_70_WINTER_2024_TV_false_JP", withGenre)
	assert.Equal(t, withGenre, key([]*string{new("Action")}, []*string{new("Isekai")}), "the same search, the same key")
	assert.NotEqual(t, withGenre, key([]*string{new("Action")}, []*string{new("Romance")}), "other tags, another key")
	assert.NotEqual(t, withGenre, key([]*string{new("Isekai")}, []*string{new("Action")}), "a genre is not a tag")

	assert.Equal(t, "ListManga", ListMangaCacheKey(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil))
	assert.Equal(t, "ListManga_2_x_10_[SCORE_DESC]_[FINISHED]_7_SPRING_2020_MANGA_KR_true",
		ListMangaCacheKey(new(2), new("x"), new(10), []*anilist.MediaSort{new(anilist.MediaSortScoreDesc)}, []*anilist.MediaStatus{new(anilist.MediaStatusFinished)},
			nil, nil, new(7), new(anilist.MediaSeasonSpring), new(2020), new(anilist.MediaFormatManga), new("KR"), new(true)))
	mangaKey := func() string {
		return ListMangaCacheKey(nil, nil, nil, nil, nil, []*string{new("Drama"), new("Comedy")}, []*string{new("Tragedy")}, nil, nil, nil, nil, nil, nil)
	}
	assert.Equal(t, "ListManga_[Drama Comedy]_[Tragedy]", mangaKey())
	assert.Equal(t, mangaKey(), mangaKey(), "the same search, the same key")
}

func missedSequelsCollection(entries ...*anilist.AnimeCollectionWithRelations_MediaListCollection_Lists_Entries) *anilist.AnimeCollectionWithRelations {
	return &anilist.AnimeCollectionWithRelations{MediaListCollection: &anilist.AnimeCollectionWithRelations_MediaListCollection{
		Lists: []*anilist.AnimeCollectionWithRelations_MediaListCollection_Lists{
			{Status: new(anilist.MediaListStatusCompleted), Entries: entries},
		},
	}}
}

func withSequel(id int, sequel *anilist.BaseAnime) *anilist.AnimeCollectionWithRelations_MediaListCollection_Lists_Entries {
	media := &anilist.CompleteAnime{ID: id, Relations: &anilist.CompleteAnime_Relations{}}
	if sequel != nil {
		media.Relations.Edges = []*anilist.CompleteAnime_Relations_Edges{
			{RelationType: new(anilist.MediaRelationPrequel), Node: &anilist.BaseAnime{ID: id - 1, Status: new(anilist.MediaStatusFinished)}},
			{RelationType: new(anilist.MediaRelationSequel), Node: sequel},
		}
	}
	return &anilist.AnimeCollectionWithRelations_MediaListCollection_Lists_Entries{Media: media}
}

// TestCharListMissedSequels locks which sequels the home page suggests: the first SEQUEL
// edge of each anime in Completed, Repeating or Paused, if it is finished or releasing and
// not in the collection. At most 10 ids are asked for.
func TestCharListMissedSequels(t *testing.T) {
	hm := useTestHookManager(t)
	client := &customQueryRecorder{answer: decodeAnswer(t, `{"Page":{"media":[{"id":101},{"id":102}]}}`)}

	collection := missedSequelsCollection(
		withSequel(1, &anilist.BaseAnime{ID: 101, Status: new(anilist.MediaStatusFinished)}),
		withSequel(2, &anilist.BaseAnime{ID: 102, Status: new(anilist.MediaStatusReleasing)}),
		withSequel(3, &anilist.BaseAnime{ID: 103, Status: new(anilist.MediaStatusNotYetReleased)}), // not out yet
		withSequel(4, &anilist.BaseAnime{ID: 2, Status: new(anilist.MediaStatusFinished)}),         // already in the collection
		withSequel(5, nil), // no sequel
	)
	// Lists that aren't Completed, Repeating or Paused are ignored.
	collection.MediaListCollection.Lists = append(collection.MediaListCollection.Lists,
		&anilist.AnimeCollectionWithRelations_MediaListCollection_Lists{Status: new(anilist.MediaListStatusCurrent), Entries: []*anilist.AnimeCollectionWithRelations_MediaListCollection_Lists_Entries{
			withSequel(6, &anilist.BaseAnime{ID: 106, Status: new(anilist.MediaStatusFinished)}),
		}},
		&anilist.AnimeCollectionWithRelations_MediaListCollection_Lists{Status: nil, Entries: []*anilist.AnimeCollectionWithRelations_MediaListCollection_Lists_Entries{
			withSequel(7, &anilist.BaseAnime{ID: 107, Status: new(anilist.MediaStatusFinished)}),
		}},
	)

	got, err := ListMissedSequels(client, collection, testLogger(), "tok")
	require.NoError(t, err)
	assert.Equal(t, []int{101, 102}, []int{got[0].ID, got[1].ID}, "the answer, in AniList's order")

	query, vars := client.lastRequest(t)
	assert.Equal(t, anilist.SearchBaseAnimeByIdsDocument, query)
	assert.ElementsMatch(t, []interface{}{float64(101), float64(102)}, vars["ids"])
	assert.Equal(t, float64(1), vars["page"])
	assert.Equal(t, float64(50), vars["perPage"])
	assert.Equal(t, false, vars["inCollection"])
	assert.Equal(t, "START_DATE_DESC", vars["sort"], "a single value, not a list")
	assert.Equal(t, []string{"tok"}, client.tokens[0])

	t.Run("nothing to ask for", func(t *testing.T) {
		calls := client.calls()
		got, err := ListMissedSequels(client, missedSequelsCollection(withSequel(5, nil)), testLogger(), "")
		require.NoError(t, err)
		assert.Empty(t, got)
		assert.NotNil(t, got)
		assert.Equal(t, calls, client.calls(), "no request")
	})

	t.Run("at most 10 ids", func(t *testing.T) {
		entries := make([]*anilist.AnimeCollectionWithRelations_MediaListCollection_Lists_Entries, 0)
		for i := 0; i < 12; i++ {
			entries = append(entries, withSequel(1000+i*10, &anilist.BaseAnime{ID: 5000 + i, Status: new(anilist.MediaStatusFinished)}))
		}
		_, err := ListMissedSequels(client, missedSequelsCollection(entries...), testLogger(), "")
		require.NoError(t, err)
		_, vars := client.lastRequest(t)
		assert.Len(t, vars["ids"], 10, "which 10 depends on map order")
	})

	t.Run("a sequel without a status", func(t *testing.T) {
		// Regression test for #193: the status was dereferenced without a check (a panic,
		// turned into an error, so the whole row failed). A sequel without a status is now
		// skipped and the others are still asked for.
		calls := client.calls()
		got, err := ListMissedSequels(client, missedSequelsCollection(withSequel(1, &anilist.BaseAnime{ID: 101})), testLogger(), "")
		require.NoError(t, err)
		assert.Empty(t, got)
		assert.Equal(t, calls, client.calls(), "nothing to ask for: no request")

		_, err = ListMissedSequels(client, missedSequelsCollection(
			withSequel(1, &anilist.BaseAnime{ID: 101}),
			withSequel(2, &anilist.BaseAnime{ID: 102, Status: new(anilist.MediaStatusFinished)}),
		), testLogger(), "")
		require.NoError(t, err)
		_, vars := client.lastRequest(t)
		assert.Equal(t, []interface{}{float64(102)}, vars["ids"])
	})

	t.Run("no media in the answer", func(t *testing.T) {
		client.answer = decodeAnswer(t, `{"Page":{}}`)
		t.Cleanup(func() { client.answer = decodeAnswer(t, `{"Page":{"media":[{"id":101},{"id":102}]}}`) })
		_, err := ListMissedSequels(client, missedSequelsCollection(withSequel(1, &anilist.BaseAnime{ID: 101, Status: new(anilist.MediaStatusFinished)})), testLogger(), "")
		assert.EqualError(t, err, "no data found")
	})

	t.Run("the request fails", func(t *testing.T) {
		client.err = errors.New("offline")
		t.Cleanup(func() { client.err = nil })
		_, err := ListMissedSequels(client, missedSequelsCollection(withSequel(1, &anilist.BaseAnime{ID: 101, Status: new(anilist.MediaStatusFinished)})), testLogger(), "")
		assert.EqualError(t, err, "offline")
	})

	t.Run("hooks can answer, change the query or the result", func(t *testing.T) {
		calls := client.calls()
		id := hm.OnListMissedSequelsRequested().BindFunc(func(e hook_resolver.Resolver) error {
			ev := e.(*anilist.ListMissedSequelsRequestedEvent)
			ev.List = []*anilist.BaseAnime{{ID: 999}}
			ev.PreventDefault()
			return e.Next()
		})
		got, err := ListMissedSequels(client, collection, testLogger(), "")
		require.NoError(t, err)
		assert.Equal(t, 999, got[0].ID)
		assert.Equal(t, calls, client.calls(), "prevented: no request")
		hm.OnListMissedSequelsRequested().Unbind(id)

		hm.OnListMissedSequelsRequested().BindFunc(func(e hook_resolver.Resolver) error {
			ev := e.(*anilist.ListMissedSequelsRequestedEvent)
			ev.Query = "query Changed { x }"
			ev.Variables["perPage"] = 5
			return e.Next()
		})
		hm.OnListMissedSequels().BindFunc(func(e hook_resolver.Resolver) error {
			ev := e.(*anilist.ListMissedSequelsEvent)
			ev.List = ev.List[:1]
			return e.Next()
		})
		got, err = ListMissedSequels(client, collection, testLogger(), "")
		require.NoError(t, err)
		assert.Len(t, got, 1)
		query, vars := client.lastRequest(t)
		assert.Equal(t, "query Changed { x }", query)
		assert.Equal(t, float64(5), vars["perPage"])

		hm.OnListMissedSequels().BindFunc(func(e hook_resolver.Resolver) error {
			return errors.New("hook failed")
		})
		_, err = ListMissedSequels(client, collection, testLogger(), "")
		assert.EqualError(t, err, "hook failed")
	})
}
