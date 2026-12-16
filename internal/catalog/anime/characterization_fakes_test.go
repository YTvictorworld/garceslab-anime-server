package anime_test

// Characterization helpers for the catalog side of the anime model (schedule items and
// NormalizedMedia). Since S-17b P4 the entries with local files live in internal/library/entries;
// these builders are a copy of the in-memory AniList builders of its
// characterization_fakes_test.go, so the catalog tests don't need local files.

import (
	"fmt"
	"seanime/internal/modules/catalog/contracts/anilist"
)

// charMedia builds a BaseAnime. Each option changes one field.
type charMediaOpt func(*anilist.BaseAnime)

func charMedia(id int, title string, opts ...charMediaOpt) *anilist.BaseAnime {
	status := anilist.MediaStatusFinished
	format := anilist.MediaFormatTv
	episodes := 12
	romaji := title + " (romaji)"
	banner := fmt.Sprintf("https://img.invalid/banner/%d.jpg", id)
	cover := fmt.Sprintf("https://img.invalid/cover/%d.jpg", id)
	m := &anilist.BaseAnime{
		ID:          id,
		Status:      &status,
		Format:      &format,
		Episodes:    &episodes,
		BannerImage: &banner,
		CoverImage:  &anilist.BaseAnime_CoverImage{Large: &cover},
		Title: &anilist.BaseAnime_Title{
			English: &title,
			Romaji:  &romaji,
		},
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

func withEpisodes(n int) charMediaOpt {
	return func(m *anilist.BaseAnime) { m.Episodes = &n }
}

func withStatus(s anilist.MediaStatus) charMediaOpt {
	return func(m *anilist.BaseAnime) { m.Status = &s }
}

func withFormat(f anilist.MediaFormat) charMediaOpt {
	return func(m *anilist.BaseAnime) { m.Format = &f }
}

func withNextAiring(episode, airingAt, timeUntilAiring int) charMediaOpt {
	return func(m *anilist.BaseAnime) {
		m.NextAiringEpisode = &anilist.BaseAnime_NextAiringEpisode{Episode: episode, AiringAt: airingAt, TimeUntilAiring: timeUntilAiring}
	}
}

func withUserPreferred(title string) charMediaOpt {
	return func(m *anilist.BaseAnime) { m.Title.UserPreferred = &title }
}

// charEntry is one list entry of the AniList collection.
type charEntry struct {
	media    *anilist.BaseAnime
	status   anilist.MediaListStatus
	progress int
	score    float64
	repeat   int
}

// charCollection builds an AniList collection with one list per status, in the order the
// statuses first appear.
func charCollection(entries ...charEntry) *anilist.AnimeCollection {
	lists := make([]*anilist.AnimeCollection_MediaListCollection_Lists, 0)
	byStatus := map[anilist.MediaListStatus]*anilist.AnimeCollection_MediaListCollection_Lists{}
	for i, e := range entries {
		list, ok := byStatus[e.status]
		if !ok {
			status := e.status
			name := string(status)
			list = &anilist.AnimeCollection_MediaListCollection_Lists{Status: &status, Name: &name}
			byStatus[e.status] = list
			lists = append(lists, list)
		}
		status := e.status
		progress := e.progress
		score := e.score
		repeat := e.repeat
		list.Entries = append(list.Entries, &anilist.AnimeListEntry{
			ID:       1000 + i,
			Media:    e.media,
			Status:   &status,
			Progress: &progress,
			Score:    &score,
			Repeat:   &repeat,
		})
	}
	return &anilist.AnimeCollection{MediaListCollection: &anilist.AnimeCollection_MediaListCollection{Lists: lists}}
}
