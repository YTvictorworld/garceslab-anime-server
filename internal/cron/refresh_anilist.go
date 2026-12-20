package cron

import (
	"seanime/internal/events"
)

func RefreshAnilistDataJob(c *JobCtx) {
	defer func() {
		if r := recover(); r != nil {
		}
	}()

	if !c.App.HasLibrarySettings() {
		return
	}

	// Refresh the Anilist Collection
	animeCollection, _ := c.App.RefreshAnimeCollection()
	c.App.SendEvent(events.RefreshedAnilistAnimeCollection, animeCollection)

	mangaCollection, _ := c.App.RefreshMangaCollection()
	c.App.SendEvent(events.RefreshedAnilistMangaCollection, mangaCollection)
}
