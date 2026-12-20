package cron

import (
	"context"
	"seanime/internal/modules/catalog/contracts/anilist"
	"time"
)

// App is what the background jobs use from the server. internal/host passes it (an adapter over
// core.App until core.App goes away, refactor step S-19), so this package doesn't import core.
type App interface {
	// IsOffline reports whether the server runs in offline mode (no job runs then).
	IsOffline() bool
	// IsSimulatedUser reports whether the AniList user is the simulated (no account) one.
	IsSimulatedUser() bool
	// HasLibrarySettings reports whether the app settings and their library section are loaded.
	HasLibrarySettings() bool
	RefreshAnimeCollection() (*anilist.AnimeCollection, error)
	RefreshMangaCollection() (*anilist.MangaCollection, error)
	// SendEvent sends a websocket event to every client.
	SendEvent(t string, payload interface{})
	// RefetchReleases asks the updater to fetch the latest release if it is time to.
	RefetchReleases()
	// FetchAnnouncements asks the updater for the announcements.
	FetchAnnouncements()
}

type JobCtx struct {
	App App
}

// intervals are how often each job runs.
type intervals struct {
	refreshAnilist          time.Duration
	refreshAnilistSimulated time.Duration
	refetchRelease          time.Duration
	refetchAnnouncements    time.Duration
}

// defaultIntervals are the server's.
func defaultIntervals() intervals {
	return intervals{
		refreshAnilist:          10 * time.Minute,
		refreshAnilistSimulated: 30 * time.Minute,
		refetchRelease:          1 * time.Hour,
		refetchAnnouncements:    10 * time.Minute,
	}
}

// RunJobs starts the background jobs. They run for as long as the process does.
func RunJobs(app App) {
	runJobs(context.Background(), app, defaultIntervals())
}

// runJobs starts the background jobs until ctx ends (tests end it; the server never does).
func runJobs(ctx context.Context, app App, every intervals) {

	// Run the jobs only if the server is online
	jobCtx := &JobCtx{
		App: app,
	}

	refreshAnilistTicker := time.NewTicker(every.refreshAnilist)
	refreshAnilistSimulatedTicker := time.NewTicker(every.refreshAnilistSimulated)
	refetchReleaseTicker := time.NewTicker(every.refetchRelease)
	refetchAnnouncementsTicker := time.NewTicker(every.refetchAnnouncements)

	go func() {
		defer refreshAnilistTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-refreshAnilistTicker.C:
				if app.IsOffline() || app.IsSimulatedUser() {
					continue
				}
				RefreshAnilistDataJob(jobCtx)
			}
		}
	}()

	go func() {
		defer refreshAnilistSimulatedTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-refreshAnilistSimulatedTicker.C:
				if app.IsOffline() || !app.IsSimulatedUser() {
					continue
				}
				RefreshAnilistDataJob(jobCtx)
			}
		}
	}()

	// Offline mode is parked (internal/parked/offline): no more "sync local data" job.

	go func() {
		defer refetchReleaseTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-refetchReleaseTicker.C:
				if app.IsOffline() {
					continue
				}
				app.RefetchReleases()
			}
		}
	}()

	go func() {
		defer refetchAnnouncementsTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-refetchAnnouncementsTicker.C:
				if app.IsOffline() {
					continue
				}
				app.FetchAnnouncements()
			}
		}
	}()

}
