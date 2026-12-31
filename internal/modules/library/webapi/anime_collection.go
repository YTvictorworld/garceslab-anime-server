package webapi

import (
	"context"
	"errors"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/shared/httpx"

	// The schedule items stay on the catalog side; codegen reads "@returns []anime.ScheduleItem" by
	// package name, which both packages share (anime), so that comment keeps its spelling.
	cataloganime "seanime/internal/catalog/anime"
	"seanime/internal/database/db_bridge"
	anime "seanime/internal/library/entries"
	"seanime/internal/torrentstream"
	"seanime/internal/util"
	"strings"

	"github.com/labstack/echo/v4"
)

// HandleGetLibraryCollection
//
//	@summary returns the main local anime collection.
//	@desc This creates a new LibraryCollection struct and returns it.
//	@desc This is used to get the main anime collection of the user.
//	@desc It uses the cached Anilist anime collection for the GET method.
//	@desc It refreshes the AniList anime collection if the POST method is used.
//	@route /api/v1/library/collection [GET,POST]
//	@returns anime.LibraryCollection
func (h *WebHandler) HandleGetLibraryCollection(c echo.Context) error {

	animeCollection, err := h.App.GetAnimeCollectionCtx(c.Request().Context(), false)
	if err != nil {
		return httpx.Error(c, err)
	}

	if animeCollection == nil {
		return httpx.Data(c, &anime.LibraryCollection{})
	}

	// Nakama is parked (internal/parked/nakama, S-16c): the library is always this server's own
	// local files, never a Nakama host's shared library.
	lfs, _, err := db_bridge.GetLocalFiles(h.App.Database())
	if err != nil {
		return httpx.Error(c, err)
	}

	libraryCollection, err := anime.NewLibraryCollection(c.Request().Context(), &anime.NewLibraryCollectionOptions{
		HookManager:         h.App.HookManager(),
		AnimeCollection:     animeCollection,
		PlatformRef:         h.App.AnilistPlatformRef(),
		LocalFiles:          lfs,
		MetadataProviderRef: h.App.MetadataProviderRef(),
	})
	if err != nil {
		return httpx.Error(c, err)
	}

	// Streaming entries (torrent, debrid, online) in the library. Whether they are included, the
	// default source and the availability are the profile's own (#101).
	inc := h.streamingInLibrary(c.Request().Context())
	if inc.torrent || inc.online || inc.debrid {
		h.App.TorrentstreamRepository().HydrateStreamCollection(&torrentstream.HydrateStreamCollectionOptions{
			AnimeCollection:     animeCollection,
			LibraryCollection:   libraryCollection,
			MetadataProviderRef: h.App.MetadataProviderRef(),
		})

		if inc.availability && libraryCollection.Stream != nil {
			libraryCollection.Stream.ContinueWatchingList = h.App.WithEpisodeAvailability(
				libraryCollection.Stream.ContinueWatchingList,
			)
		}
	}

	// Hydrate total library size
	if libraryCollection != nil && libraryCollection.Stats != nil {
		libraryCollection.Stats.TotalSize = util.Bytes(h.App.LibrarySize())
	}

	return httpx.Data(c, libraryCollection)
}

//----------------------------------------------------------------------------------------------------------------------------------------------------

// HandleGetAnimeCollectionSchedule
//
//	@summary returns anime collection schedule
//	@desc This is used by the "Schedule" page to display the anime schedule.
//	@route /api/v1/library/schedule [GET]
//	@returns []anime.ScheduleItem
func (h *WebHandler) HandleGetAnimeCollectionSchedule(c echo.Context) error {

	// Invalidate the cache when the Anilist collection is refreshed
	h.App.AddOnRefreshAnilistCollectionFunc("HandleGetAnimeCollectionSchedule", func() {
		cataloganime.ClearScheduleCache()
	})

	if ret, ok := cataloganime.GetScheduleCacheFor(profiles.IDFromContext(c.Request().Context())); ok { // profiles-hook
		return httpx.Data(c, ret)
	}

	animeSchedule, err := h.App.AnilistPlatformRef().Get().GetAnimeAiringSchedule(c.Request().Context())
	if err != nil {
		return httpx.Error(c, err)
	}

	animeCollection, err := h.App.GetAnimeCollectionCtx(c.Request().Context(), false)
	if err != nil {
		return httpx.Error(c, err)
	}

	ret := cataloganime.GetScheduleItems(h.App.HookManager(), animeSchedule, animeCollection)

	cataloganime.SetScheduleCacheFor(profiles.IDFromContext(c.Request().Context()), ret) // profiles-hook

	return httpx.Data(c, ret)
}

// HandleAddUnknownMedia
//
//	@summary adds the given media to the user's AniList planning collections
//	@desc Since media not found in the user's AniList collection are not displayed in the library, this route is used to add them.
//	@desc The response is ignored in the frontend, the client should just refetch the entire library collection.
//	@route /api/v1/library/unknown-media [POST]
//	@returns anilist.AnimeCollection
func (h *WebHandler) HandleAddUnknownMedia(c echo.Context) error {

	type body struct {
		MediaIds []int `json:"mediaIds"`
	}

	b := new(body)
	if err := c.Bind(b); err != nil {
		return httpx.Error(c, err)
	}

	// Add non-added media entries to AniList collection
	if err := h.App.AnilistPlatformRef().Get().AddMediaToCollection(c.Request().Context(), b.MediaIds); err != nil {
		return httpx.Error(c, errors.New("error: Anilist responded with an error, this is most likely a rate limit issue"))
	}

	// Bypass the cache
	animeCollection, err := h.App.GetAnimeCollectionCtx(c.Request().Context(), true)
	if err != nil {
		return httpx.Error(c, errors.New("error: Anilist responded with an error, wait one minute before refreshing"))
	}

	return httpx.Data(c, animeCollection)

}

// libraryStreams is which streaming entries the library collection shows.
type libraryStreams struct {
	torrent, debrid, online bool
	// availability: the continue watching list shows whether each episode is available.
	availability bool
}

// streamingInLibrary reads, for the profile in ctx (#101: its own preferences over the server's
// values), which streaming entries the library collection shows. Torrent and debrid streaming
// must also be on for the server.
func (h *WebHandler) streamingInLibrary(ctx context.Context) libraryStreams {
	ts := h.App.EffectiveTorrentstream(ctx, h.App.TorrentstreamSettings())
	debrid := h.App.EffectiveDebrid(ctx, h.App.DebridSettings())
	lib := h.App.EffectiveSettings(ctx, h.App.Settings()).GetLibrary()
	ret := libraryStreams{
		torrent: ts != nil && ts.Enabled && ts.IncludeInLibrary,
		debrid:  debrid != nil && debrid.Enabled && debrid.IncludeDebridStreamInLibrary,
		online:  lib.EnableOnlinestream && lib.IncludeOnlineStreamingInLibrary,
	}
	usesOnlineSource := lib.DefaultPlaybackSource == "onlinestream" || strings.HasPrefix(lib.DefaultPlaybackSource, "ext:")
	ret.availability = lib.ShowTorrentAvailability && !usesOnlineSource && (ret.torrent || ret.debrid)
	return ret
}
