package contracts

import "time"

// MediaFillerItem is a media's filler episodes as the catalog stores them (media_fillers): the
// filler manager and the plugins read them. It was internal/database/db.MediaFillerItem until
// refactor step S-19 (c).
type MediaFillerItem struct {
	DbId           uint      `json:"dbId"`
	Provider       string    `json:"provider"`
	Slug           string    `json:"slug"`
	MediaId        int       `json:"mediaId"`
	LastFetchedAt  time.Time `json:"lastFetchedAt"`
	FillerEpisodes []string  `json:"fillerEpisodes"`
}
