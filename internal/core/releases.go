package core

import (
	"context"
	"errors"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/anime"
	"seanime/internal/modules/catalog/contracts/platform"
	releases "seanime/internal/modules/releases/contracts"
	"seanime/internal/util"
)

// buildReleases builds the releases module's services on an AniList platform, with the
// constructor internal/host passes (ConfigOptions.NewReleases; nil: none, mobile/).
func (a *App) buildReleases(platformRef *util.Ref[platform.Platform]) releases.Releases {
	if a.newReleases == nil {
		return nil
	}
	return a.newReleases(ReleasesDeps{
		Logger:              a.Logger,
		TorrentRepository:   a.TorrentRepository,
		MetadataProviderRef: a.MetadataProviderRef,
		PlatformRef:         platformRef,
		HookManager:         a.HookManager,
	})
}

// startEpisodeAvailability builds the episode availability monitor (the releases module's,
// ConfigOptions.NewEpisodeAvailability): it searches the selected provider with search and
// refreshes the library and the missing episodes when a status changes.
func (a *App) startEpisodeAvailability(search releases.AutoSelect) {
	episodeAvailability := a.newEpisodeAvailability(
		func(ctx context.Context, providerID string, media *anilist.BaseAnime, episodeNumber int) (bool, error) {
			torrents, err := search.SearchFresh(ctx, media, episodeNumber, &anime.AutoSelectProfile{
				Providers: []string{providerID},
			})
			if errors.Is(err, releases.ErrNoTorrentsFound) {
				return false, nil
			}
			return len(torrents) > 0, err
		},
		func() (string, bool) {
			provider, found := a.TorrentRepository.GetSelectedAnimeProviderExtension()
			if !found {
				return "", false
			}
			return provider.GetID(), true
		},
		func() {
			a.WSEventManager.SendEvent(events.InvalidateQueries, []string{
				events.GetLibraryCollectionEndpoint,
				events.GetMissingEpisodesEndpoint,
			})
		},
	)
	a.episodeAvailability = episodeAvailability
	a.AddCleanupFunction(episodeAvailability.Stop)
}
