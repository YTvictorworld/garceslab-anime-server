package anilistapi

import (
	"fmt"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/extensions/contracts/hook"
	"strings"

	"github.com/goccy/go-json"
	"github.com/rs/zerolog"
)

// hooks is the server's hook manager (S-18b (d)).
func ListMissedSequels(
	hooks hook.Manager,
	client anilist.AnilistClient,
	animeCollectionWithRelations *anilist.AnimeCollectionWithRelations,
	logger *zerolog.Logger,
	token string,
) (ret []*anilist.BaseAnime, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()

	variables := map[string]interface{}{}
	variables["page"] = 1
	variables["perPage"] = 50

	ids := make(map[int]struct{})
	for _, list := range animeCollectionWithRelations.GetMediaListCollection().GetLists() {
		if list.Status == nil || !(*list.Status == anilist.MediaListStatusCompleted || *list.Status == anilist.MediaListStatusRepeating || *list.Status == anilist.MediaListStatusPaused) || list.Entries == nil {
			continue
		}
		for _, entry := range list.Entries {
			if _, ok := ids[entry.GetMedia().GetID()]; !ok {
				edges := entry.GetMedia().GetRelations().GetEdges()
				var sequel *anilist.BaseAnime
				for _, edge := range edges {
					if edge.GetRelationType() != nil && *edge.GetRelationType() == anilist.MediaRelationSequel {
						sequel = edge.GetNode()
						break
					}
				}

				if sequel == nil {
					continue
				}

				// Check if sequel is already in the list
				_, found := animeCollectionWithRelations.FindAnime(sequel.GetID())
				if found {
					continue
				}

				// Garceslab Anime (#193): a sequel without a status is skipped (it panicked, and
				// the recovered panic failed the whole list).
				if status := sequel.GetStatus(); status != nil && (*status == anilist.MediaStatusFinished || *status == anilist.MediaStatusReleasing) {
					ids[sequel.GetID()] = struct{}{}
				}
			}

		}
	}

	idsSlice := make([]int, 0, len(ids))
	for id := range ids {
		idsSlice = append(idsSlice, id)
	}

	if len(idsSlice) == 0 {
		return []*anilist.BaseAnime{}, nil
	}

	if len(idsSlice) > 10 {
		idsSlice = idsSlice[:10]
	}

	variables["ids"] = idsSlice
	variables["inCollection"] = false
	variables["sort"] = anilist.MediaSortStartDateDesc

	// Event
	hooks = hook.OrNone(hooks)
	reqEvent := &anilist.ListMissedSequelsRequestedEvent{
		AnimeCollectionWithRelations: animeCollectionWithRelations,
		Variables:                    variables,
		List:                         make([]*anilist.BaseAnime, 0),
		Query:                        anilist.SearchBaseAnimeByIdsDocument,
	}
	err = hooks.OnListMissedSequelsRequested().Trigger(reqEvent)
	if err != nil {
		return nil, err
	}

	// If the hook prevented the default behavior, return the data
	if reqEvent.DefaultPrevented {
		return reqEvent.List, nil
	}

	requestBody, err := json.Marshal(map[string]interface{}{
		"query":     reqEvent.Query,
		"variables": reqEvent.Variables,
	})
	if err != nil {
		return nil, err
	}

	data, err := client.CustomQuery(requestBody, logger, token)
	if err != nil {
		return nil, err
	}

	m, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var searchRes *anilist.SearchBaseAnimeByIds
	if err := json.Unmarshal(m, &searchRes); err != nil {
		return nil, err
	}

	if searchRes == nil || searchRes.Page == nil || searchRes.Page.Media == nil {
		return nil, fmt.Errorf("no data found")
	}

	// Event
	event := &anilist.ListMissedSequelsEvent{
		List: searchRes.Page.Media,
	}
	err = hooks.OnListMissedSequels().Trigger(event)
	if err != nil {
		return nil, err
	}

	return event.List, nil
}

// ListAnimeQuery is the query of the anime search page (ListAnimeM): the generated ListAnime
// query with the country filter. Garceslab Anime (#188): ListAnimeM sent a countryOfOrigin
// variable, but the generated query neither declared nor used it, so AniList ignored it and the
// country filter did nothing. The generated query (queries/anime.graphql, client_gen.go) is left
// as it is: regenerating it with the new variable would also give the generated ListAnime method
// (the plugins' "list anime") a country argument it would send as null when unset, and whether
// AniList treats an explicit null like a missing filter can't be checked here (the generated
// client already avoids sending isAdult as null, through ListAnimeAll). ListAnimeM sends only the
// variables that are set, so an unset country is absent, as the other filters already are.
var ListAnimeQuery = strings.NewReplacer(
	"$isAdult: Boolean)", "$isAdult: Boolean, $countryOfOrigin: CountryCode)",
	"isAdult: $isAdult,", "isAdult: $isAdult, countryOfOrigin: $countryOfOrigin,",
).Replace(anilist.ListAnimeDocument)

func ListAnimeM(
	client anilist.AnilistClient,
	Page *int,
	Search *string,
	PerPage *int,
	Sort []*anilist.MediaSort,
	Status []*anilist.MediaStatus,
	Genres []*string,
	Tags []*string,
	AverageScoreGreater *int,
	Season *anilist.MediaSeason,
	SeasonYear *int,
	Format *anilist.MediaFormat,
	IsAdult *bool,
	CountryOfOrigin *string,
	logger *zerolog.Logger,
	token string,
) (*anilist.ListAnime, error) {

	variables := map[string]interface{}{}
	if Page != nil {
		variables["page"] = *Page
	}
	if Search != nil {
		variables["search"] = *Search
	}
	if PerPage != nil {
		variables["perPage"] = *PerPage
	}
	if Sort != nil {
		variables["sort"] = Sort
	}
	if Status != nil {
		variables["status"] = Status
	}
	if Genres != nil {
		variables["genres"] = Genres
	}
	if Tags != nil {
		variables["tags"] = Tags
	}
	if AverageScoreGreater != nil {
		variables["averageScore_greater"] = *AverageScoreGreater
	}
	if Season != nil {
		variables["season"] = *Season
	}
	if SeasonYear != nil {
		variables["seasonYear"] = *SeasonYear
	}
	if Format != nil {
		variables["format"] = *Format
	}
	if IsAdult != nil {
		variables["isAdult"] = *IsAdult
	}
	if CountryOfOrigin != nil {
		variables["countryOfOrigin"] = *CountryOfOrigin
	}
	requestBody, err := json.Marshal(map[string]interface{}{
		"query":     ListAnimeQuery,
		"variables": variables,
	})
	if err != nil {
		return nil, err
	}

	data, err := client.CustomQuery(requestBody, logger, token)
	if err != nil {
		return nil, err
	}

	var listMediaF anilist.ListAnime
	m, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(m, &listMediaF); err != nil {
		return nil, err
	}

	return &listMediaF, nil
}

func ListMangaM(
	client anilist.AnilistClient,
	Page *int,
	Search *string,
	PerPage *int,
	Sort []*anilist.MediaSort,
	Status []*anilist.MediaStatus,
	Genres []*string,
	Tags []*string,
	AverageScoreGreater *int,
	Year *int,
	Format *anilist.MediaFormat,
	CountryOfOrigin *string,
	IsAdult *bool,
	logger *zerolog.Logger,
	token string,
) (*anilist.ListManga, error) {

	variables := map[string]interface{}{}
	if Page != nil {
		variables["page"] = *Page
	}
	if Search != nil {
		variables["search"] = *Search
	}
	if PerPage != nil {
		variables["perPage"] = *PerPage
	}
	if Sort != nil {
		variables["sort"] = Sort
	}
	if Status != nil {
		variables["status"] = Status
	}
	if Genres != nil {
		variables["genres"] = Genres
	}
	if Tags != nil {
		variables["tags"] = Tags
	}
	if AverageScoreGreater != nil {
		variables["averageScore_greater"] = *AverageScoreGreater * 10
	}
	if Year != nil {
		variables["startDate_greater"] = new(fmt.Sprintf("%d0000", *Year))
		variables["startDate_lesser"] = new(fmt.Sprintf("%d0000", *Year+1))
	}
	if Format != nil {
		variables["format"] = *Format
	}
	if CountryOfOrigin != nil {
		variables["countryOfOrigin"] = *CountryOfOrigin
	}
	if IsAdult != nil {
		variables["isAdult"] = *IsAdult
	}

	requestBody, err := json.Marshal(map[string]interface{}{
		"query":     anilist.ListMangaDocument,
		"variables": variables,
	})
	if err != nil {
		return nil, err
	}

	data, err := client.CustomQuery(requestBody, logger, token)
	if err != nil {
		return nil, err
	}

	var listMediaF anilist.ListManga
	m, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(m, &listMediaF); err != nil {
		return nil, err
	}

	return &listMediaF, nil
}

func ListRecentAiringAnimeM(
	client anilist.AnilistClient,
	Page *int,
	Search *string,
	PerPage *int,
	AiringAtGreater *int,
	AiringAtLesser *int,
	NotYetAired *bool,
	Sort []*anilist.AiringSort,
	logger *zerolog.Logger,
	token string,
) (*anilist.ListRecentAnime, error) {

	variables := map[string]interface{}{}
	if Page != nil {
		variables["page"] = *Page
	}
	if Search != nil {
		variables["search"] = *Search
	}
	if PerPage != nil {
		variables["perPage"] = *PerPage
	}
	if AiringAtGreater != nil {
		variables["airingAt_greater"] = *AiringAtGreater
	}
	if AiringAtLesser != nil {
		variables["airingAt_lesser"] = *AiringAtLesser
	}
	if NotYetAired != nil {
		variables["notYetAired"] = *NotYetAired
	}
	if Sort != nil {
		variables["sort"] = Sort
	} else {
		variables["sort"] = []*anilist.AiringSort{new(anilist.AiringSortTimeDesc)}
	}

	requestBody, err := json.Marshal(map[string]interface{}{
		"query":     ListRecentAiringAnimeQuery,
		"variables": variables,
	})
	if err != nil {
		return nil, err
	}

	data, err := client.CustomQuery(requestBody, logger, token)
	if err != nil {
		return nil, err
	}

	var listMediaF anilist.ListRecentAnime
	m, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(m, &listMediaF); err != nil {
		return nil, err
	}

	return &listMediaF, nil
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func ListAnimeCacheKey(
	Page *int,
	Search *string,
	PerPage *int,
	Sort []*anilist.MediaSort,
	Status []*anilist.MediaStatus,
	Genres []*string,
	Tags []*string,
	AverageScoreGreater *int,
	Season *anilist.MediaSeason,
	SeasonYear *int,
	Format *anilist.MediaFormat,
	IsAdult *bool,
	CountryOfOrigin *string,
) string {

	key := "ListAnime"
	if Page != nil {
		key += fmt.Sprintf("_%d", *Page)
	}
	if Search != nil {
		key += fmt.Sprintf("_%s", *Search)
	}
	if PerPage != nil {
		key += fmt.Sprintf("_%d", *PerPage)
	}
	if Sort != nil {
		key += fmt.Sprintf("_%v", Sort)
	}
	if Status != nil {
		key += fmt.Sprintf("_%v", Status)
	}
	if Genres != nil {
		key += fmt.Sprintf("_%v", cacheKeyStrings(Genres))
	}
	if Tags != nil {
		key += fmt.Sprintf("_%v", cacheKeyStrings(Tags))
	}
	if AverageScoreGreater != nil {
		key += fmt.Sprintf("_%d", *AverageScoreGreater)
	}
	if Season != nil {
		key += fmt.Sprintf("_%s", *Season)
	}
	if SeasonYear != nil {
		key += fmt.Sprintf("_%d", *SeasonYear)
	}
	if Format != nil {
		key += fmt.Sprintf("_%s", *Format)
	}
	if IsAdult != nil {
		key += fmt.Sprintf("_%t", *IsAdult)
	}
	if CountryOfOrigin != nil {
		key += fmt.Sprintf("_%s", *CountryOfOrigin)
	}
	return key

}
func ListMangaCacheKey(
	Page *int,
	Search *string,
	PerPage *int,
	Sort []*anilist.MediaSort,
	Status []*anilist.MediaStatus,
	Genres []*string,
	Tags []*string,
	AverageScoreGreater *int,
	Season *anilist.MediaSeason,
	SeasonYear *int,
	Format *anilist.MediaFormat,
	CountryOfOrigin *string,
	IsAdult *bool,
) string {

	key := "ListManga"
	if Page != nil {
		key += fmt.Sprintf("_%d", *Page)
	}
	if Search != nil {
		key += fmt.Sprintf("_%s", *Search)
	}
	if PerPage != nil {
		key += fmt.Sprintf("_%d", *PerPage)
	}
	if Sort != nil {
		key += fmt.Sprintf("_%v", Sort)
	}
	if Status != nil {
		key += fmt.Sprintf("_%v", Status)
	}
	if Genres != nil {
		key += fmt.Sprintf("_%v", cacheKeyStrings(Genres))
	}
	if Tags != nil {
		key += fmt.Sprintf("_%v", cacheKeyStrings(Tags))
	}
	if AverageScoreGreater != nil {
		key += fmt.Sprintf("_%d", *AverageScoreGreater)
	}
	if Season != nil {
		key += fmt.Sprintf("_%s", *Season)
	}
	if SeasonYear != nil {
		key += fmt.Sprintf("_%d", *SeasonYear)
	}
	if Format != nil {
		key += fmt.Sprintf("_%s", *Format)
	}
	if CountryOfOrigin != nil {
		key += fmt.Sprintf("_%s", *CountryOfOrigin)
	}
	if IsAdult != nil {
		key += fmt.Sprintf("_%t", *IsAdult)
	}

	return key

}

// cacheKeyStrings returns the values of a []*string for a cache key (nil entries left out).
// Garceslab Anime (#187): the keys printed the slice itself, i.e. pointer addresses, so a search
// with a genre or a tag got a new key every time and was never answered from the cache.
func cacheKeyStrings(values []*string) []string {
	ret := make([]string, 0, len(values))
	for _, v := range values {
		if v != nil {
			ret = append(ret, *v)
		}
	}
	return ret
}

const ListRecentAiringAnimeQuery = `query ListRecentAnime ($page: Int, $perPage: Int, $airingAt_greater: Int, $airingAt_lesser: Int, $sort: [AiringSort], $notYetAired: Boolean = false) {
	Page(page: $page, perPage: $perPage) {
		pageInfo {
			hasNextPage
			total
			perPage
			currentPage
			lastPage
		}
		airingSchedules(notYetAired: $notYetAired, sort: $sort, airingAt_greater: $airingAt_greater, airingAt_lesser: $airingAt_lesser) {
			id
			airingAt
			episode
			timeUntilAiring
			media {
				... baseAnime
			}
		}
	}
}
fragment baseAnime on Media {
	id
	idMal
	siteUrl
	status(version: 2)
	season
	type
	format
	bannerImage
	episodes
	synonyms
	isAdult
	countryOfOrigin
	meanScore
	description
	genres
	duration
	trailer {
		id
		site
		thumbnail
	}
	title {
		userPreferred
		romaji
		english
		native
	}
	coverImage {
		extraLarge
		large
		medium
		color
	}
	startDate {
		year
		month
		day
	}
	endDate {
		year
		month
		day
	}
	nextAiringEpisode {
		airingAt
		timeUntilAiring
		episode
	}
}
  `
