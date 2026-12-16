package anilistapi

import (
	"context"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/util"
)

func GetStats(ctx context.Context, stats *anilist.ViewerStats) (ret *anilist.Stats, err error) {
	defer util.HandlePanicInModuleWithError("api/anilist/GetStats", &err)

	allStats := stats.GetViewer().GetStatistics()

	ret = &anilist.Stats{
		AnimeStats: &anilist.AnimeStats{
			Count:           allStats.GetAnime().GetCount(),
			MinutesWatched:  allStats.GetAnime().GetMinutesWatched(),
			EpisodesWatched: allStats.GetAnime().GetEpisodesWatched(),
			MeanScore:       allStats.GetAnime().GetMeanScore(),
			Genres:          allStats.GetAnime().GetGenres(),
			Formats:         allStats.GetAnime().GetFormats(),
			Statuses:        allStats.GetAnime().GetStatuses(),
			Studios:         allStats.GetAnime().GetStudios(),
			Scores:          allStats.GetAnime().GetScores(),
			StartYears:      allStats.GetAnime().GetStartYears(),
			ReleaseYears:    allStats.GetAnime().GetReleaseYears(),
		},
		MangaStats: &anilist.MangaStats{
			Count:        allStats.GetManga().GetCount(),
			ChaptersRead: allStats.GetManga().GetChaptersRead(),
			MeanScore:    allStats.GetManga().GetMeanScore(),
			Genres:       allStats.GetManga().GetGenres(),
			Statuses:     allStats.GetManga().GetStatuses(),
			Scores:       allStats.GetManga().GetScores(),
			StartYears:   allStats.GetManga().GetStartYears(),
			ReleaseYears: allStats.GetManga().GetReleaseYears(),
		},
	}

	return ret, nil
}
