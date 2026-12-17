package anilistapi

import (
	"context"
	"errors"
	"net/http"
	"seanime/internal/modules/catalog/contracts/anilist"
	"strings"
	"testing"

	"github.com/goccy/go-json"
	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A made-up token: it only has to be non-empty. No real AniList token is ever used.
const fakeAniListToken = "fake-token-for-tests"

const fakeMediaJSON = `{"id":%d,"title":{"english":"Fake %d","romaji":"Fake Romaji %d"},"status":"RELEASING","format":"TV","episodes":12}`

func fakeMedia(id int) string {
	return strings.NewReplacer("%d", itoa(id)).Replace(fakeMediaJSON)
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

// TestCharClientOperations locks, for each AniList operation of the client: the GraphQL
// operation name it sends, the variables (nil arguments are sent as null), the token it sends
// and how the answer is read back into the generated types.
func TestCharClientOperations(t *testing.T) {
	srv := newFakeAniListServer(t)
	client := NewAnilistClient(srv.transport, fakeAniListToken, "")
	ctx := context.Background()

	ids := []*int{new(2), new(1)}
	season := anilist.MediaSeasonWinter
	format := anilist.MediaFormatTv
	releasing := anilist.MediaStatusReleasing
	sortStart := anilist.MediaSortStartDateDesc

	tests := []struct {
		name      string
		operation string
		answer    string
		call      func() (any, error)
		variables string
		check     func(t *testing.T, res any)
	}{
		{
			name:      "anime collection",
			operation: "AnimeCollection",
			answer:    `{"data":{"MediaListCollection":{"lists":[{"status":"CURRENT","name":"Watching","isCustomList":false,"entries":[{"id":7,"progress":3,"status":"CURRENT","media":` + fakeMedia(21) + `}]}]}}}`,
			call:      func() (any, error) { return client.AnimeCollection(ctx, new("alice")) },
			variables: `{"userName":"alice"}`,
			check: func(t *testing.T, res any) {
				c := res.(*anilist.AnimeCollection)
				require.Len(t, c.MediaListCollection.Lists, 1)
				entry := c.MediaListCollection.Lists[0].Entries[0]
				assert.Equal(t, 7, entry.ID)
				assert.Equal(t, 3, *entry.Progress)
				assert.Equal(t, 21, entry.Media.ID)
				assert.Equal(t, "Fake 21", *entry.Media.Title.English)
			},
		},
		{
			name:      "anime collection tags",
			operation: "AnimeCollectionTags",
			answer:    `{"data":{"MediaListCollection":{"lists":[{"entries":[{"media":{"id":21,"tags":[{"name":"Isekai"}]}}]}]}}}`,
			call:      func() (any, error) { return client.AnimeCollectionTags(ctx, nil) },
			variables: `{"userName":null}`,
			check: func(t *testing.T, res any) {
				c := res.(*anilist.AnimeCollectionTags)
				assert.Equal(t, "Isekai", c.MediaListCollection.Lists[0].Entries[0].Media.Tags[0].Name)
			},
		},
		{
			name:      "anime collection with relations",
			operation: "AnimeCollectionWithRelations",
			answer:    `{"data":{"MediaListCollection":{"lists":[{"status":"COMPLETED","entries":[{"media":{"id":21,"relations":{"edges":[{"relationType":"SEQUEL","node":` + fakeMedia(22) + `}]}}}]}]}}}`,
			call:      func() (any, error) { return client.AnimeCollectionWithRelations(ctx, new("alice")) },
			variables: `{"userName":"alice"}`,
			check: func(t *testing.T, res any) {
				c := res.(*anilist.AnimeCollectionWithRelations)
				edge := c.MediaListCollection.Lists[0].Entries[0].Media.Relations.Edges[0]
				assert.Equal(t, anilist.MediaRelationSequel, *edge.RelationType)
				assert.Equal(t, 22, edge.Node.ID)
			},
		},
		{
			name:      "anime by MAL id",
			operation: "BaseAnimeByMalId",
			answer:    `{"data":{"Media":` + fakeMedia(21) + `}}`,
			call:      func() (any, error) { return client.BaseAnimeByMalID(ctx, new(5)) },
			variables: `{"id":5}`,
			check: func(t *testing.T, res any) {
				assert.Equal(t, 21, res.(*anilist.BaseAnimeByMalID).Media.ID)
			},
		},
		{
			name:      "anime by id",
			operation: "BaseAnimeById",
			answer:    `{"data":{"Media":` + fakeMedia(21) + `}}`,
			call:      func() (any, error) { return client.BaseAnimeByID(ctx, new(21)) },
			variables: `{"id":21}`,
			check: func(t *testing.T, res any) {
				m := res.(*anilist.BaseAnimeByID).Media
				assert.Equal(t, anilist.MediaStatusReleasing, *m.Status)
				assert.Equal(t, anilist.MediaFormatTv, *m.Format)
				assert.Equal(t, 12, *m.Episodes)
			},
		},
		{
			name:      "search anime by ids",
			operation: "SearchBaseAnimeByIds",
			answer:    `{"data":{"Page":{"pageInfo":{"hasNextPage":true},"media":[` + fakeMedia(1) + `,` + fakeMedia(2) + `]}}}`,
			call: func() (any, error) {
				return client.SearchBaseAnimeByIds(ctx, ids, new(1), new(2), []*anilist.MediaStatus{&releasing}, new(false), []*anilist.MediaSort{&sortStart}, &season, new(2024), new("Action"), &format)
			},
			// The ids keep the order they were given in.
			variables: `{"ids":[2,1],"page":1,"perPage":2,"status":["RELEASING"],"inCollection":false,"sort":["START_DATE_DESC"],"season":"WINTER","year":2024,"genre":"Action","format":"TV"}`,
			check: func(t *testing.T, res any) {
				p := res.(*anilist.SearchBaseAnimeByIds).Page
				assert.True(t, *p.PageInfo.HasNextPage)
				assert.Len(t, p.Media, 2)
			},
		},
		{
			name:      "complete anime by id",
			operation: "CompleteAnimeById",
			answer:    `{"data":{"Media":{"id":21,"relations":{"edges":[{"relationType":"PREQUEL","node":` + fakeMedia(20) + `}]}}}}`,
			call:      func() (any, error) { return client.CompleteAnimeByID(ctx, new(21)) },
			variables: `{"id":21}`,
			check: func(t *testing.T, res any) {
				assert.Equal(t, 20, res.(*anilist.CompleteAnimeByID).Media.Relations.Edges[0].Node.ID)
			},
		},
		{
			name:      "anime details by id",
			operation: "AnimeDetailsById",
			answer:    `{"data":{"Media":{"siteUrl":"https://anilist.co/anime/21","studios":{"nodes":[{"id":3,"name":"Studio Fake"}]}}}}`,
			call:      func() (any, error) { return client.AnimeDetailsByID(ctx, new(21)) },
			variables: `{"id":21}`,
			check: func(t *testing.T, res any) {
				assert.Equal(t, "Studio Fake", res.(*anilist.AnimeDetailsByID).Media.Studios.Nodes[0].Name)
			},
		},
		{
			name:      "list anime with the adult filter set",
			operation: "ListAnime",
			answer:    `{"data":{"Page":{"pageInfo":{"total":40,"perPage":20,"currentPage":1,"lastPage":2,"hasNextPage":true},"media":[` + fakeMedia(21) + `]}}}`,
			call: func() (any, error) {
				return client.ListAnime(ctx, new(1), new("fake"), new(20), []*anilist.MediaSort{&sortStart}, nil, []*string{new("Action")}, nil, new(70), &season, new(2024), &format, new(false))
			},
			variables: `{"page":1,"search":"fake","perPage":20,"sort":["START_DATE_DESC"],"status":null,"genres":["Action"],"tags":null,"averageScore_greater":70,"season":"WINTER","seasonYear":2024,"format":"TV","isAdult":false}`,
			check: func(t *testing.T, res any) {
				p := res.(*anilist.ListAnime).Page
				assert.Equal(t, 40, *p.PageInfo.Total)
				assert.Equal(t, 21, p.Media[0].ID)
			},
		},
		{
			// Without the adult filter the client sends a different query (ListAnimeAll, no
			// isAdult variable) and copies its answer into a ListAnime.
			name:      "list anime without the adult filter",
			operation: "ListAnimeAll",
			answer:    `{"data":{"Page":{"pageInfo":{"total":3,"perPage":20,"currentPage":1,"lastPage":1,"hasNextPage":false},"media":[` + fakeMedia(21) + `]}}}`,
			call: func() (any, error) {
				return client.ListAnime(ctx, new(1), nil, new(20), nil, nil, nil, nil, nil, nil, nil, nil, nil)
			},
			variables: `{"page":1,"search":null,"perPage":20,"sort":null,"status":null,"genres":null,"tags":null,"averageScore_greater":null,"season":null,"seasonYear":null,"format":null}`,
			check: func(t *testing.T, res any) {
				p := res.(*anilist.ListAnime).Page
				assert.Equal(t, 3, *p.PageInfo.Total)
				assert.False(t, *p.PageInfo.HasNextPage)
				assert.Equal(t, 21, p.Media[0].ID)
			},
		},
		{
			name:      "recent anime",
			operation: "ListRecentAnime",
			answer:    `{"data":{"Page":{"pageInfo":{"hasNextPage":false},"airingSchedules":[{"id":9,"airingAt":1700000000,"episode":4,"timeUntilAiring":60,"media":` + fakeMedia(21) + `}]}}}`,
			call: func() (any, error) {
				return client.ListRecentAnime(ctx, new(1), new(10), new(100), new(200), new(true))
			},
			variables: `{"page":1,"perPage":10,"airingAt_greater":100,"airingAt_lesser":200,"notYetAired":true}`,
			check: func(t *testing.T, res any) {
				s := res.(*anilist.ListRecentAnime).Page.AiringSchedules[0]
				assert.Equal(t, 4, s.Episode)
				assert.Equal(t, 21, s.Media.ID)
			},
		},
		{
			name:      "airing schedule",
			operation: "AnimeAiringSchedule",
			answer:    `{"data":{"ongoing":{"media":[{"id":21,"idMal":5,"upcoming":{"nodes":[{"airingAt":1700000000,"episode":4}]}}]},"upcoming":{"media":[]}}}`,
			call: func() (any, error) {
				return client.AnimeAiringSchedule(ctx, ids, &season, new(2025), new(anilist.MediaSeasonFall), new(2024), new(anilist.MediaSeasonSpring), new(2025))
			},
			variables: `{"ids":[2,1],"season":"WINTER","seasonYear":2025,"previousSeason":"FALL","previousSeasonYear":2024,"nextSeason":"SPRING","nextSeasonYear":2025}`,
			check: func(t *testing.T, res any) {
				s := res.(*anilist.AnimeAiringSchedule)
				assert.Equal(t, 21, s.Ongoing.Media[0].ID)
				assert.Equal(t, 4, s.Ongoing.Media[0].Upcoming.Nodes[0].Episode)
				assert.Nil(t, s.OngoingNext)
				assert.Empty(t, s.Upcoming.Media)
			},
		},
		{
			name:      "airing schedule of given ids",
			operation: "AnimeAiringScheduleRaw",
			answer:    `{"data":{"Page":{"media":[{"id":21}]}}}`,
			call:      func() (any, error) { return client.AnimeAiringScheduleRaw(ctx, ids) },
			variables: `{"ids":[2,1]}`,
			check: func(t *testing.T, res any) {
				assert.Equal(t, 21, res.(*anilist.AnimeAiringScheduleRaw).Page.Media[0].ID)
			},
		},
		{
			name:      "update entry",
			operation: "UpdateMediaListEntry",
			answer:    `{"data":{"SaveMediaListEntry":{"id":77}}}`,
			call: func() (any, error) {
				return client.UpdateMediaListEntry(ctx, new(21), new(anilist.MediaListStatusCurrent), new(80), new(3), &anilist.FuzzyDateInput{Year: new(2024), Month: new(1), Day: new(2)}, nil)
			},
			variables: `{"mediaId":21,"status":"CURRENT","scoreRaw":80,"progress":3,"startedAt":{"year":2024,"month":1,"day":2},"completedAt":null}`,
			check: func(t *testing.T, res any) {
				assert.Equal(t, 77, res.(*anilist.UpdateMediaListEntry).SaveMediaListEntry.ID)
			},
		},
		{
			name:      "update entry progress",
			operation: "UpdateMediaListEntryProgress",
			answer:    `{"data":{"SaveMediaListEntry":{"id":77}}}`,
			call: func() (any, error) {
				return client.UpdateMediaListEntryProgress(ctx, new(21), new(4), new(anilist.MediaListStatusCompleted))
			},
			variables: `{"mediaId":21,"progress":4,"status":"COMPLETED"}`,
			check: func(t *testing.T, res any) {
				assert.Equal(t, 77, res.(*anilist.UpdateMediaListEntryProgress).SaveMediaListEntry.ID)
			},
		},
		{
			name:      "update entry repeat",
			operation: "UpdateMediaListEntryRepeat",
			answer:    `{"data":{"SaveMediaListEntry":{"id":77}}}`,
			call:      func() (any, error) { return client.UpdateMediaListEntryRepeat(ctx, new(21), new(2)) },
			variables: `{"mediaId":21,"repeat":2}`,
			check: func(t *testing.T, res any) {
				assert.Equal(t, 77, res.(*anilist.UpdateMediaListEntryRepeat).SaveMediaListEntry.ID)
			},
		},
		{
			name:      "delete entry",
			operation: "DeleteEntry",
			answer:    `{"data":{"DeleteMediaListEntry":{"deleted":true}}}`,
			call:      func() (any, error) { return client.DeleteEntry(ctx, new(77)) },
			variables: `{"mediaListEntryId":77}`,
			check: func(t *testing.T, res any) {
				assert.True(t, *res.(*anilist.DeleteEntry).DeleteMediaListEntry.Deleted)
			},
		},
		{
			name:      "manga collection",
			operation: "MangaCollection",
			answer:    `{"data":{"MediaListCollection":{"lists":[{"status":"CURRENT","entries":[{"id":8,"progress":10,"media":{"id":30,"format":"MANGA","chapters":100}}]}]}}}`,
			call:      func() (any, error) { return client.MangaCollection(ctx, new("alice")) },
			variables: `{"userName":"alice"}`,
			check: func(t *testing.T, res any) {
				e := res.(*anilist.MangaCollection).MediaListCollection.Lists[0].Entries[0]
				assert.Equal(t, 30, e.Media.ID)
				assert.Equal(t, 100, *e.Media.Chapters)
			},
		},
		{
			name:      "manga collection tags",
			operation: "MangaCollectionTags",
			answer:    `{"data":{"MediaListCollection":{"lists":[{"entries":[{"media":{"id":30,"tags":[{"name":"Drama"}]}}]}]}}}`,
			call:      func() (any, error) { return client.MangaCollectionTags(ctx, new("alice")) },
			variables: `{"userName":"alice"}`,
			check: func(t *testing.T, res any) {
				assert.Equal(t, "Drama", res.(*anilist.MangaCollectionTags).MediaListCollection.Lists[0].Entries[0].Media.Tags[0].Name)
			},
		},
		{
			name:      "search manga",
			operation: "SearchBaseManga",
			answer:    `{"data":{"Page":{"media":[{"id":30}]}}}`,
			call: func() (any, error) {
				return client.SearchBaseManga(ctx, new(1), new(5), []*anilist.MediaSort{&sortStart}, new("fake"), nil)
			},
			variables: `{"page":1,"perPage":5,"sort":["START_DATE_DESC"],"search":"fake","status":null}`,
			check: func(t *testing.T, res any) {
				assert.Equal(t, 30, res.(*anilist.SearchBaseManga).Page.Media[0].ID)
			},
		},
		{
			name:      "manga by id",
			operation: "BaseMangaById",
			answer:    `{"data":{"Media":{"id":30,"format":"NOVEL"}}}`,
			call:      func() (any, error) { return client.BaseMangaByID(ctx, new(30)) },
			variables: `{"id":30}`,
			check: func(t *testing.T, res any) {
				assert.Equal(t, anilist.MediaFormatNovel, *res.(*anilist.BaseMangaByID).Media.Format)
			},
		},
		{
			name:      "manga details by id",
			operation: "MangaDetailsById",
			answer:    `{"data":{"Media":{"siteUrl":"https://anilist.co/manga/30"}}}`,
			call:      func() (any, error) { return client.MangaDetailsByID(ctx, new(30)) },
			variables: `{"id":30}`,
			check: func(t *testing.T, res any) {
				assert.Equal(t, "https://anilist.co/manga/30", *res.(*anilist.MangaDetailsByID).Media.SiteURL)
			},
		},
		{
			name:      "list manga with the adult filter set",
			operation: "ListManga",
			answer:    `{"data":{"Page":{"pageInfo":{"total":1},"media":[{"id":30}]}}}`,
			call: func() (any, error) {
				return client.ListManga(ctx, new(1), nil, new(20), nil, nil, nil, nil, nil, new("20200000"), new("20210000"), nil, new("JP"), new(true))
			},
			variables: `{"page":1,"search":null,"perPage":20,"sort":null,"status":null,"genres":null,"tags":null,"averageScore_greater":null,"startDate_greater":"20200000","startDate_lesser":"20210000","format":null,"countryOfOrigin":"JP","isAdult":true}`,
			check: func(t *testing.T, res any) {
				assert.Equal(t, 30, res.(*anilist.ListManga).Page.Media[0].ID)
			},
		},
		{
			name:      "list manga without the adult filter",
			operation: "ListMangaAll",
			answer:    `{"data":{"Page":{"pageInfo":{"total":1,"hasNextPage":false},"media":[{"id":30}]}}}`,
			call: func() (any, error) {
				return client.ListManga(ctx, new(1), nil, new(20), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
			},
			variables: `{"page":1,"search":null,"perPage":20,"sort":null,"status":null,"genres":null,"tags":null,"averageScore_greater":null,"startDate_greater":null,"startDate_lesser":null,"format":null,"countryOfOrigin":null}`,
			check: func(t *testing.T, res any) {
				p := res.(*anilist.ListManga).Page
				assert.Equal(t, 1, *p.PageInfo.Total)
				assert.Equal(t, 30, p.Media[0].ID)
			},
		},
		{
			name:      "viewer stats",
			operation: "ViewerStats",
			answer:    `{"data":{"Viewer":{"statistics":{"anime":{"count":5,"minutesWatched":600,"episodesWatched":24,"meanScore":75.5},"manga":{"count":2,"chaptersRead":40}}}}}`,
			call:      func() (any, error) { return client.ViewerStats(ctx) },
			variables: ``,
			check: func(t *testing.T, res any) {
				s := res.(*anilist.ViewerStats).Viewer.Statistics
				assert.Equal(t, 5, s.Anime.Count)
				assert.Equal(t, 40, s.Manga.ChaptersRead)
			},
		},
		{
			name:      "studio details",
			operation: "StudioDetails",
			answer:    `{"data":{"Studio":{"id":3,"name":"Studio Fake","isAnimationStudio":true}}}`,
			call:      func() (any, error) { return client.StudioDetails(ctx, new(3)) },
			variables: `{"id":3}`,
			check: func(t *testing.T, res any) {
				assert.Equal(t, "Studio Fake", res.(*anilist.StudioDetails).Studio.Name)
			},
		},
		{
			name:      "viewer",
			operation: "GetViewer",
			answer:    `{"data":{"Viewer":{"name":"fake-user","options":{"displayAdultContent":false}}}}`,
			call:      func() (any, error) { return client.GetViewer(ctx) },
			variables: ``,
			check: func(t *testing.T, res any) {
				assert.Equal(t, "fake-user", res.(*anilist.GetViewer).Viewer.Name)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv.respond(tt.operation, tt.answer)
			before := len(srv.received())

			res, err := tt.call()
			require.NoError(t, err)

			reqs := srv.received()
			require.Len(t, reqs, before+1, "one request per call")
			got := reqs[len(reqs)-1]
			assert.Equal(t, tt.operation, got.OperationName)
			if tt.variables == "" {
				// Operations without arguments send no variables at all.
				assert.Empty(t, got.Variables)
			} else {
				assert.JSONEq(t, tt.variables, string(got.Variables))
			}
			// Every request carries the token, even the ones that don't need it.
			assert.Equal(t, "Bearer "+fakeAniListToken, got.Authorization)
			assert.Equal(t, "application/json", got.Headers.Get("Content-Type"))
			assert.Equal(t, "application/json", got.Headers.Get("Accept"))
			assert.True(t, strings.Contains(got.Query, tt.operation), "the query document is the operation's")
			tt.check(t, res)

			// A GraphQL error: no result, the error.
			srv.respond(tt.operation, `{"data":null,"errors":[{"message":"boom"}]}`)
			res, err = tt.call()
			assert.Nil(t, res)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "boom")
		})
	}
}

// TestCharClientWithoutTokenRefusesAccountOperations: the operations on the user's account
// fail with ErrNotAuthenticated before sending anything; the public ones are sent without an
// Authorization header.
func TestCharClientWithoutTokenRefusesAccountOperations(t *testing.T) {
	srv := newFakeAniListServer(t)
	srv.respond("BaseAnimeById", `{"data":{"Media":`+fakeMedia(21)+`}}`)

	// The fake server is set up as a custom provider without a token, headers or the
	// "authenticated" flag, so a client without a token is not authenticated.
	client := NewAnilistClient(srv.transport, "", "")
	require.False(t, client.IsAuthenticated())
	ctx := context.Background()

	accountCalls := map[string]func() error{
		"AnimeCollection":              func() error { _, err := client.AnimeCollection(ctx, nil); return err },
		"AnimeCollectionTags":          func() error { _, err := client.AnimeCollectionTags(ctx, nil); return err },
		"AnimeCollectionWithRelations": func() error { _, err := client.AnimeCollectionWithRelations(ctx, nil); return err },
		"GetViewer":                    func() error { _, err := client.GetViewer(ctx); return err },
		"MangaCollection":              func() error { _, err := client.MangaCollection(ctx, nil); return err },
		"MangaCollectionTags":          func() error { _, err := client.MangaCollectionTags(ctx, nil); return err },
		"ViewerStats":                  func() error { _, err := client.ViewerStats(ctx); return err },
		"UpdateMediaListEntry": func() error {
			_, err := client.UpdateMediaListEntry(ctx, new(1), nil, nil, nil, nil, nil)
			return err
		},
		"UpdateMediaListEntryProgress": func() error {
			_, err := client.UpdateMediaListEntryProgress(ctx, new(1), new(1), nil)
			return err
		},
		"UpdateMediaListEntryRepeat": func() error {
			_, err := client.UpdateMediaListEntryRepeat(ctx, new(1), new(1))
			return err
		},
		"DeleteEntry": func() error { _, err := client.DeleteEntry(ctx, new(1)); return err },
	}
	for name, call := range accountCalls {
		assert.ErrorIs(t, call(), anilist.ErrNotAuthenticated, name)
	}
	assert.Empty(t, srv.received(), "nothing is sent without a token")

	res, err := client.BaseAnimeByID(ctx, new(21))
	require.NoError(t, err)
	assert.Equal(t, 21, res.Media.ID)
	assert.Empty(t, srv.last(t).Authorization)
}

// TestCharClientFollowsTheCurrentRequestProvider: the endpoint and the authentication rule
// come from the process-wide request provider at the time of each request, not from when the
// client was built.
func TestCharClientFollowsTheCurrentRequestProvider(t *testing.T) {
	tr := NewTransport()
	t.Cleanup(tr.UseOfficialAPI)
	tr.UseOfficialAPI()
	client := NewAnilistClient(tr, "", "") // built while the official API is selected

	assert.Equal(t, OfficialRequestProviderName, tr.CurrentRequestProviderName())
	assert.False(t, client.IsAuthenticated(), "official API, no token")
	assert.True(t, NewAnilistClient(tr, "  x ", "").IsAuthenticated(), "official API, any non-blank token")
	assert.False(t, NewAnilistClient(tr, "   ", "").IsAuthenticated(), "official API, blank token")

	srv := newFakeAniListServerOn(t, tr) // switches the provider to the fake endpoint
	srv.respond("BaseAnimeById", `{"data":{"Media":`+fakeMedia(21)+`}}`)
	assert.Equal(t, "fake", tr.CurrentRequestProviderName())

	_, err := client.BaseAnimeByID(context.Background(), new(21))
	require.NoError(t, err)
	assert.Len(t, srv.received(), 1, "the client built before the switch uses the new endpoint")

	// A custom provider with its own token sends it instead of the client's, and its headers.
	require.NoError(t, tr.UseCustomAPI(CustomClientConfig{
		Endpoint: srv.URL,
		Token:    " provider-token ",
		Headers:  map[string]string{" X-Fake ": " yes ", "": "dropped"},
	}))
	assert.Equal(t, CustomRequestProviderName, tr.CurrentRequestProviderName(), "a custom provider without a name is called \"custom\"")
	tokenClient := NewAnilistClient(tr, fakeAniListToken, "")
	_, err = tokenClient.BaseAnimeByID(context.Background(), new(21))
	require.NoError(t, err)
	last := srv.last(t)
	assert.Equal(t, "Bearer provider-token", last.Authorization)
	assert.Equal(t, "yes", last.Headers.Get("X-Fake"))
	assert.True(t, client.IsAuthenticated(), "a provider token makes every client authenticated")

	// "authenticated" or an Authorization header also count.
	require.NoError(t, tr.UseCustomAPI(CustomClientConfig{Endpoint: srv.URL, Authenticated: true}))
	assert.True(t, client.IsAuthenticated())
	require.NoError(t, tr.UseCustomAPI(CustomClientConfig{Endpoint: srv.URL, Headers: map[string]string{"authorization": "Bearer h"}}))
	assert.True(t, client.IsAuthenticated())
	require.NoError(t, tr.UseCustomAPI(CustomClientConfig{Endpoint: srv.URL}))
	assert.False(t, client.IsAuthenticated())

	// Invalid endpoints are refused and keep the current provider.
	assert.EqualError(t, tr.UseCustomAPI(CustomClientConfig{Endpoint: "  "}), "anilist: custom api endpoint is empty")
	assert.EqualError(t, tr.UseCustomAPI(CustomClientConfig{Endpoint: "/relative"}), "anilist: custom api endpoint must be absolute")
	assert.EqualError(t, tr.SetRequestProvider(nil), "anilist: request provider is nil")
	assert.Equal(t, srv.URL, tr.CurrentRequestProvider().ApiUrl())

	// A client with no inner client is never authenticated.
	assert.False(t, (&AnilistClientImpl{}).IsAuthenticated())
	assert.Equal(t, "/fake/cache", NewAnilistClient(tr, "", "/fake/cache").GetCacheDir())
}

// TestCharClientErrorAnswers locks how failed answers come back.
func TestCharClientErrorAnswers(t *testing.T) {
	srv := newFakeAniListServer(t)
	client := NewAnilistClient(srv.transport, fakeAniListToken, "")
	ctx := context.Background()

	t.Run("GraphQL error with HTTP 200", func(t *testing.T) {
		srv.respond("BaseAnimeById", `{"data":null,"errors":[{"message":"Not Found.","status":404}]}`)
		res, err := client.BaseAnimeByID(ctx, new(21))
		assert.Nil(t, res)
		var errResp *clientv2.ErrorResponse
		require.True(t, errors.As(err, &errResp))
		require.NotNil(t, errResp.GqlErrors)
		assert.Nil(t, errResp.NetworkError)
		assert.Equal(t, "Not Found.", (*errResp.GqlErrors)[0].Message)
		assert.Contains(t, err.Error(), "Not Found.")
		// The cache layer looks for "404" in this text to tell "not found" from "AniList
		// down"; with HTTP 200 the error's "status" is dropped, so it isn't there.
		assert.NotContains(t, err.Error(), "404")
	})

	t.Run("GraphQL error with an HTTP error code", func(t *testing.T) {
		srv.respondWith("BaseAnimeById", fakeAniListResponse{Status: http.StatusNotFound, Body: `{"data":null,"errors":[{"message":"Not Found.","status":404}]}`})
		_, err := client.BaseAnimeByID(ctx, new(21))
		var errResp *clientv2.ErrorResponse
		require.True(t, errors.As(err, &errResp))
		require.NotNil(t, errResp.NetworkError)
		assert.Equal(t, http.StatusNotFound, errResp.NetworkError.Code)
		require.NotNil(t, errResp.GqlErrors, "both the HTTP error and the GraphQL errors are kept")
		assert.Contains(t, err.Error(), "404")
	})

	t.Run("HTTP error with a body that is not JSON", func(t *testing.T) {
		srv.respondWith("BaseAnimeById", fakeAniListResponse{Status: http.StatusInternalServerError, Body: `upstream exploded`})
		_, err := client.BaseAnimeByID(ctx, new(21))
		var errResp *clientv2.ErrorResponse
		require.True(t, errors.As(err, &errResp))
		assert.Equal(t, http.StatusInternalServerError, errResp.NetworkError.Code)
		assert.Equal(t, "Response body upstream exploded", errResp.NetworkError.Message)
		assert.Nil(t, errResp.GqlErrors)
	})

	t.Run("HTTP 200 with a body that is not JSON", func(t *testing.T) {
		srv.respond("BaseAnimeById", `<html>maintenance</html>`)
		_, err := client.BaseAnimeByID(ctx, new(21))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to decode data <html>maintenance</html>")
	})

	t.Run("data that doesn't fit the type", func(t *testing.T) {
		srv.respond("BaseAnimeById", `{"data":{"Media":{"id":"not a number"}}}`)
		_, err := client.BaseAnimeByID(ctx, new(21))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to decode data into response")
	})

	t.Run("gzip answers are unpacked", func(t *testing.T) {
		srv.respondWith("BaseAnimeById", fakeAniListResponse{Status: http.StatusOK, Gzip: true, Body: `{"data":{"Media":` + fakeMedia(21) + `}}`})
		res, err := client.BaseAnimeByID(ctx, new(21))
		require.NoError(t, err)
		assert.Equal(t, 21, res.Media.ID)
	})

	t.Run("a broken gzip answer", func(t *testing.T) {
		// Go's HTTP client unpacks gzip itself (and removes the header), so the client's own
		// "gzip decode failed" branch never runs: a broken body fails while reading it.
		srv.respondWith("BaseAnimeById", fakeAniListResponse{Status: http.StatusOK, Headers: map[string]string{"Content-Encoding": "gzip"}, Body: `not gzip`})
		_, err := client.BaseAnimeByID(ctx, new(21))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to read response body")
	})

	t.Run("a field the query didn't ask for", func(t *testing.T) {
		// The decoder is strict: an answer with a field that isn't in the generated type is
		// an error, not ignored. (A custom AniList endpoint must answer exactly the query.)
		srv.respond("BaseAnimeById", `{"data":{"Media":{"id":21,"unknownField":1}}}`)
		_, err := client.BaseAnimeByID(ctx, new(21))
		require.Error(t, err)
		assert.Contains(t, err.Error(), `struct field for "unknownField" doesn't exist`)
	})

	t.Run("a canceled context", func(t *testing.T) {
		srv.respond("BaseAnimeById", `{"data":{"Media":`+fakeMedia(21)+`}}`)
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		before := len(srv.received())
		_, err := client.BaseAnimeByID(canceled, new(21))
		assert.ErrorIs(t, err, context.Canceled)
		assert.Len(t, srv.received(), before, "nothing is sent")
	})
}

// TestCharCustomQuery locks the raw query path used by plugins, the list pages and the
// missed sequels: the body is sent as given, the "data" object comes back as generic JSON.
func TestCharCustomQuery(t *testing.T) {
	srv := newFakeAniListServer(t)
	client := NewAnilistClient(srv.transport, fakeAniListToken, "")
	logger := testLogger()

	srv.respond("Fake", `{"data":{"Media":{"id":21}}}`)
	body := []byte(`{"query":"query Fake { Media(id: 21) { id } }","operationName":"Fake","variables":{"x":1}}`)

	// The client's CustomQuery sends the token given to the call, not the client's own.
	data, err := client.CustomQuery(body, logger)
	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"Media": map[string]interface{}{"id": float64(21)}}, data)
	assert.Empty(t, srv.last(t).Authorization, "no token given: none sent, even if the client has one")
	assert.JSONEq(t, `{"x":1}`, string(srv.last(t).Variables))

	_, err = client.CustomQuery(body, logger, "call-token")
	require.NoError(t, err)
	assert.Equal(t, "Bearer call-token", srv.last(t).Authorization)

	// The exported helper marshals a map body and always passes the token.
	data, err = srv.transport.CustomQuery(map[string]interface{}{"query": "query Fake { x }", "operationName": "Fake"}, logger, "")
	require.NoError(t, err)
	assert.NotNil(t, data)

	// Only the first GraphQL error's message is returned.
	srv.respond("Fake", `{"errors":[{"message":"first"},{"message":"second"}],"data":null}`)
	_, err = client.CustomQuery(body, logger)
	assert.EqualError(t, err, "first")

	// An answer without "data" (and without errors) is an error.
	srv.respond("Fake", `{"something":"else"}`)
	_, err = client.CustomQuery(body, logger)
	assert.EqualError(t, err, "failed to parse data")

	// A "data": null answer is not an error: it returns nil.
	srv.respond("Fake", `{"data":null}`)
	data, err = client.CustomQuery(body, logger)
	assert.NoError(t, err)
	assert.Nil(t, data)

	// An answer that is not JSON.
	srv.respond("Fake", `nope`)
	_, err = client.CustomQuery(body, logger)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to decode response")

	// A JSON answer that is not an object makes the code panic; the panic is turned into an
	// error.
	srv.respond("Fake", `[1,2]`)
	_, err = client.CustomQuery(body, logger)
	assert.EqualError(t, err, "panic in customQuery")

	// gzip.
	srv.respondWith("Fake", fakeAniListResponse{Status: http.StatusOK, Gzip: true, Body: `{"data":{"ok":true}}`})
	data, err = client.CustomQuery(body, logger)
	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"ok": true}, data)

	// An HTTP error code with a JSON body is read like a success.
	srv.respondWith("Fake", fakeAniListResponse{Status: http.StatusInternalServerError, Body: `{"data":{"ok":false}}`})
	data, err = client.CustomQuery(body, logger)
	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"ok": false}, data)
}

// TestCharFetchBaseAnimeMap: one aliased query for many ids ("t<id>"), read back into a map
// by id. The request goes through the request provider, without a token.
func TestCharFetchBaseAnimeMap(t *testing.T) {
	srv := newFakeAniListServer(t)
	srv.respond("", `{"data":{"t21":`+fakeMedia(21)+`,"t22":`+fakeMedia(22)+`}}`)

	got, err := srv.transport.FetchBaseAnimeMap([]int{21, 22})
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "Fake 22", *got[22].Title.English)

	req := srv.last(t)
	assert.Empty(t, req.Authorization)
	assert.Contains(t, req.Query, "t21: Media(id: 21)")
	assert.Contains(t, req.Query, "t22: Media(id: 22)")
	assert.Equal(t, "null", string(req.Variables))

	// A key that isn't "t<number>" fails the whole call.
	srv.respond("", `{"data":{"tx":`+fakeMedia(1)+`}}`)
	_, err = srv.transport.FetchBaseAnimeMap([]int{1})
	require.Error(t, err)

	assert.Empty(t, newCompoundQuery(nil))
}

// TestCharAddMediaToPlanning: the generated client's helper adds each id to Planning with
// score 0 and progress 0. It needs a rate limiter, and (unlike AnilistClientImpl's methods) it
// doesn't check for a token first. Failures are only logged.
func TestCharAddMediaToPlanning(t *testing.T) {
	srv := newFakeAniListServer(t)
	srv.respond("UpdateMediaListEntry", `{"data":{"SaveMediaListEntry":{"id":1}}}`)
	client := NewAnilistClient(srv.transport, "", "")
	logger := testLogger()

	assert.NoError(t, AddMediaToPlanning(client.Client, nil, nil, logger), "nothing to add")
	assert.EqualError(t, AddMediaToPlanning(client.Client, []int{21}, nil, logger), "anilist: no rate limiter provided")

	require.NoError(t, AddMediaToPlanning(client.Client, []int{21}, newTestLimiter(), logger))
	req := srv.last(t)
	assert.Equal(t, "UpdateMediaListEntry", req.OperationName)
	assert.JSONEq(t, `{"mediaId":21,"status":"PLANNING","scoreRaw":0,"progress":0,"startedAt":null,"completedAt":null}`, string(req.Variables))
	assert.Empty(t, req.Authorization, "sent without a token")

	srv.respond("UpdateMediaListEntry", `{"errors":[{"message":"Unauthorized."}],"data":null}`)
	assert.NoError(t, AddMediaToPlanning(client.Client, []int{22}, newTestLimiter(), logger), "errors are only logged")
}
