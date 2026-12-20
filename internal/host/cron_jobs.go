package host

import (
	"seanime/internal/core"
	"seanime/internal/cron"
	"seanime/internal/modules/catalog/contracts/anilist"
)

// cronApp is what the background jobs (internal/cron) use from core.App, so that package doesn't
// import core (refactor step S-19). It goes away with core.App.
type cronApp struct {
	app *core.App
}

var _ cron.App = cronApp{}

func (c cronApp) IsOffline() bool { return c.app.IsOffline() }

func (c cronApp) IsSimulatedUser() bool { return c.app.GetUser().IsSimulated }

func (c cronApp) HasLibrarySettings() bool {
	settings := c.app.Settings()
	return settings != nil && settings.Library != nil
}

func (c cronApp) RefreshAnimeCollection() (*anilist.AnimeCollection, error) {
	return c.app.RefreshAnimeCollection()
}

func (c cronApp) RefreshMangaCollection() (*anilist.MangaCollection, error) {
	return c.app.RefreshMangaCollection()
}

func (c cronApp) SendEvent(t string, payload interface{}) { c.app.WSEventManager.SendEvent(t, payload) }

func (c cronApp) RefetchReleases() { c.app.Updater.ShouldRefetchReleases() }

func (c cronApp) FetchAnnouncements() { c.app.Updater.FetchAnnouncements() }
