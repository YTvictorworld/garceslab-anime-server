package anilist

type (
	Stats struct {
		AnimeStats *AnimeStats `json:"animeStats"`
		MangaStats *MangaStats `json:"mangaStats"`
	}

	AnimeStats struct {
		Count           int                     `json:"count"`
		MinutesWatched  int                     `json:"minutesWatched"`
		EpisodesWatched int                     `json:"episodesWatched"`
		MeanScore       float64                 `json:"meanScore"`
		Genres          []*UserGenreStats       `json:"genres"`
		Formats         []*UserFormatStats      `json:"formats"`
		Statuses        []*UserStatusStats      `json:"statuses"`
		Studios         []*UserStudioStats      `json:"studios"`
		Scores          []*UserScoreStats       `json:"scores"`
		StartYears      []*UserStartYearStats   `json:"startYears"`
		ReleaseYears    []*UserReleaseYearStats `json:"releaseYears"`
	}

	MangaStats struct {
		Count        int                     `json:"count"`
		ChaptersRead int                     `json:"chaptersRead"`
		MeanScore    float64                 `json:"meanScore"`
		Genres       []*UserGenreStats       `json:"genres"`
		Statuses     []*UserStatusStats      `json:"statuses"`
		Scores       []*UserScoreStats       `json:"scores"`
		StartYears   []*UserStartYearStats   `json:"startYears"`
		ReleaseYears []*UserReleaseYearStats `json:"releaseYears"`
	}
)
