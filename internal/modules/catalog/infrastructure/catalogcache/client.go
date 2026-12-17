package catalogcache

import (
	"context"
	"encoding/json"
	"errors"
	"seanime/internal/modules/catalog/contracts/anilist"
	"time"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/rs/zerolog"
)

// upstream is what one wrapped client asks when the cache can't answer.
type upstream struct {
	anilist.CatalogUpstream
}

func (u *upstream) client() anilist.AnilistClient { return u.Client() }

func (u *upstream) report(err error) {
	if u.Report != nil {
		u.Report(err)
	}
}

func (u *upstream) isWorking() bool { return u.IsWorking == nil || u.IsWorking() }

func (u *upstream) enabled() bool { return u.Enabled == nil || u.Enabled() }

// scope keeps the answers of a logged-in client apart from the anonymous ones (a few fields,
// like isFavourite or adult results, depend on who asks).
func (u *upstream) scope() string {
	if u.client().IsAuthenticated() {
		return "auth"
	}
	return "anon"
}

// Wrap returns the cache-first client in front of upstream (anilist.CatalogCache). The cache
// implements the port, so the legacy cache layer can ask for it.
func (c *Cache) Wrap(up anilist.CatalogUpstream) anilist.AnilistClient {
	return &Client{cache: c, up: &upstream{CatalogUpstream: up}}
}

var _ anilist.CatalogCache = (*Cache)(nil)

// Client is the AniList client the catalog cache hands out: catalog reads come from the cache
// first, everything else goes to the per-user cache layer (CatalogUpstream.PerUser) unchanged.
type Client struct {
	cache *Cache
	up    *upstream
}

var _ anilist.AnilistClient = (*Client)(nil)

// Unwrap returns the per-user cache layer behind the client (its owner closes it).
func (cl *Client) Unwrap() anilist.AnilistClient { return cl.up.PerUser }

// cached answers a catalog read from the cache first (Cache.get) and decodes a copy for the
// caller. With caching switched off it asks AniList directly.
func cached[T any](ctx context.Context, cl *Client, bucket, key string, fetch func(ctx context.Context, c anilist.AnilistClient) (*T, error), expiry func(*T, time.Time) time.Time) (*T, error) {
	c := cl.up.client()
	if !cl.up.enabled() {
		res, err := fetch(ctx, c)
		cl.up.report(err)
		return res, err
	}
	r := request{scope: cl.up.scope(), bucket: bucket, key: key}
	if expiry != nil {
		r.expiry = func(v any, ttlEnd time.Time) time.Time { return expiry(v.(*T), ttlEnd) }
	}
	data, err := cl.cache.get(ctx, cl.up, r, func(ctx context.Context) (any, error) {
		res, err := fetch(ctx, c)
		// An empty answer is not an AniList failure (as in the cache layer), and neither is the
		// cache's own deadline or Close canceling the request: a rate-limited request waits for
		// AniList's Retry-After, and counting that as a failure could switch the server to
		// "AniList is down" (review of #204). Real network and server errors are reported.
		if !ownDeadline(ctx, err) {
			cl.up.report(err)
		}
		if err == nil && res == nil {
			return nil, errEmptyAnswer
		}
		return res, err
	})
	if err != nil {
		return nil, err
	}
	switch bucket {
	case BucketSchedule, BucketScheduleRaw, BucketRecentAnime:
		data = freshenJSON(data, cl.cache.now())
	}
	out := new(T)
	if err := json.Unmarshal(data, out); err != nil {
		return nil, err
	}
	return out, nil
}

// --- catalog reads: cache first ---

func (cl *Client) BaseAnimeByMalID(ctx context.Context, id *int, interceptors ...clientv2.RequestInterceptor) (*anilist.BaseAnimeByMalID, error) {
	if id == nil {
		return cl.up.client().BaseAnimeByMalID(ctx, id, interceptors...)
	}
	res, err := cached(ctx, cl, BucketBaseAnimeMal, keyOf(id), func(ctx context.Context, c anilist.AnilistClient) (*anilist.BaseAnimeByMalID, error) {
		return c.BaseAnimeByMalID(ctx, id, interceptors...)
	}, func(v *anilist.BaseAnimeByMalID, end time.Time) time.Time {
		return cl.untilAired(baseAiringAt(v.Media), end)
	})
	if err == nil {
		freshenBase(res.Media, cl.cache.now())
	}
	return res, err
}

func (cl *Client) BaseAnimeByID(ctx context.Context, id *int, interceptors ...clientv2.RequestInterceptor) (*anilist.BaseAnimeByID, error) {
	if id == nil {
		return cl.up.client().BaseAnimeByID(ctx, id, interceptors...)
	}
	res, err := cached(ctx, cl, BucketBaseAnime, keyOf(id), func(ctx context.Context, c anilist.AnilistClient) (*anilist.BaseAnimeByID, error) {
		return c.BaseAnimeByID(ctx, id, interceptors...)
	}, func(v *anilist.BaseAnimeByID, end time.Time) time.Time {
		return cl.untilAired(baseAiringAt(v.Media), end)
	})
	if err == nil {
		freshenBase(res.Media, cl.cache.now())
	}
	return res, err
}

func (cl *Client) CompleteAnimeByID(ctx context.Context, id *int, interceptors ...clientv2.RequestInterceptor) (*anilist.CompleteAnimeByID, error) {
	if id == nil {
		return cl.up.client().CompleteAnimeByID(ctx, id, interceptors...)
	}
	res, err := cached(ctx, cl, BucketCompleteAnime, keyOf(id), func(ctx context.Context, c anilist.AnilistClient) (*anilist.CompleteAnimeByID, error) {
		return c.CompleteAnimeByID(ctx, id, interceptors...)
	}, func(v *anilist.CompleteAnimeByID, end time.Time) time.Time {
		return cl.untilAired(completeAiringAt(v.Media), end)
	})
	if err == nil {
		freshenComplete(res.Media, cl.cache.now())
	}
	return res, err
}

func (cl *Client) AnimeDetailsByID(ctx context.Context, id *int, interceptors ...clientv2.RequestInterceptor) (*anilist.AnimeDetailsByID, error) {
	if id == nil {
		return cl.up.client().AnimeDetailsByID(ctx, id, interceptors...)
	}
	return cached(ctx, cl, BucketAnimeDetails, keyOf(id), func(ctx context.Context, c anilist.AnilistClient) (*anilist.AnimeDetailsByID, error) {
		return c.AnimeDetailsByID(ctx, id, interceptors...)
	}, nil)
}

func (cl *Client) BaseMangaByID(ctx context.Context, id *int, interceptors ...clientv2.RequestInterceptor) (*anilist.BaseMangaByID, error) {
	if id == nil {
		return cl.up.client().BaseMangaByID(ctx, id, interceptors...)
	}
	return cached(ctx, cl, BucketBaseManga, keyOf(id), func(ctx context.Context, c anilist.AnilistClient) (*anilist.BaseMangaByID, error) {
		return c.BaseMangaByID(ctx, id, interceptors...)
	}, nil)
}

func (cl *Client) MangaDetailsByID(ctx context.Context, id *int, interceptors ...clientv2.RequestInterceptor) (*anilist.MangaDetailsByID, error) {
	if id == nil {
		return cl.up.client().MangaDetailsByID(ctx, id, interceptors...)
	}
	return cached(ctx, cl, BucketMangaDetails, keyOf(id), func(ctx context.Context, c anilist.AnilistClient) (*anilist.MangaDetailsByID, error) {
		return c.MangaDetailsByID(ctx, id, interceptors...)
	}, nil)
}

func (cl *Client) StudioDetails(ctx context.Context, id *int, interceptors ...clientv2.RequestInterceptor) (*anilist.StudioDetails, error) {
	if id == nil {
		return cl.up.client().StudioDetails(ctx, id, interceptors...)
	}
	return cached(ctx, cl, BucketStudio, keyOf(id), func(ctx context.Context, c anilist.AnilistClient) (*anilist.StudioDetails, error) {
		return c.StudioDetails(ctx, id, interceptors...)
	}, nil)
}

func (cl *Client) SearchBaseAnimeByIds(ctx context.Context, ids []*int, page *int, perPage *int, status []*anilist.MediaStatus, inCollection *bool, sort []*anilist.MediaSort, season *anilist.MediaSeason, year *int, genre *string, format *anilist.MediaFormat, interceptors ...clientv2.RequestInterceptor) (*anilist.SearchBaseAnimeByIds, error) {
	if inCollection != nil {
		// "onList" depends on the user's list: per-user data, network first as before.
		return cl.up.PerUser.SearchBaseAnimeByIds(ctx, ids, page, perPage, status, inCollection, sort, season, year, genre, format, interceptors...)
	}
	res, err := cached(ctx, cl, BucketSearchAnimeByIds, keyOf(ids, page, perPage, status, sort, season, year, genre, format), func(ctx context.Context, c anilist.AnilistClient) (*anilist.SearchBaseAnimeByIds, error) {
		return c.SearchBaseAnimeByIds(ctx, ids, page, perPage, status, inCollection, sort, season, year, genre, format, interceptors...)
	}, nil)
	if err == nil && res.Page != nil {
		freshenBaseList(res.Page.Media, cl.cache.now())
	}
	return res, err
}

func (cl *Client) ListAnime(ctx context.Context, page *int, search *string, perPage *int, sort []*anilist.MediaSort, status []*anilist.MediaStatus, genres []*string, tags []*string, averageScoreGreater *int, season *anilist.MediaSeason, seasonYear *int, format *anilist.MediaFormat, isAdult *bool, interceptors ...clientv2.RequestInterceptor) (*anilist.ListAnime, error) {
	res, err := cached(ctx, cl, BucketListAnime, keyOf(page, search, perPage, sort, status, genres, tags, averageScoreGreater, season, seasonYear, format, isAdult), func(ctx context.Context, c anilist.AnilistClient) (*anilist.ListAnime, error) {
		return c.ListAnime(ctx, page, search, perPage, sort, status, genres, tags, averageScoreGreater, season, seasonYear, format, isAdult, interceptors...)
	}, nil)
	if err == nil && res.Page != nil {
		freshenBaseList(res.Page.Media, cl.cache.now())
	}
	return res, err
}

func (cl *Client) ListRecentAnime(ctx context.Context, page *int, perPage *int, airingAtGreater *int, airingAtLesser *int, notYetAired *bool, interceptors ...clientv2.RequestInterceptor) (*anilist.ListRecentAnime, error) {
	// The airing times are part of the key: an answer is only reused for the same time window.
	return cached(ctx, cl, BucketRecentAnime, keyOf(page, perPage, airingAtGreater, airingAtLesser, notYetAired), func(ctx context.Context, c anilist.AnilistClient) (*anilist.ListRecentAnime, error) {
		return c.ListRecentAnime(ctx, page, perPage, airingAtGreater, airingAtLesser, notYetAired, interceptors...)
	}, nil)
}

func (cl *Client) SearchBaseManga(ctx context.Context, page *int, perPage *int, sort []*anilist.MediaSort, search *string, status []*anilist.MediaStatus, interceptors ...clientv2.RequestInterceptor) (*anilist.SearchBaseManga, error) {
	return cached(ctx, cl, BucketSearchManga, keyOf(page, perPage, sort, search, status), func(ctx context.Context, c anilist.AnilistClient) (*anilist.SearchBaseManga, error) {
		return c.SearchBaseManga(ctx, page, perPage, sort, search, status, interceptors...)
	}, nil)
}

func (cl *Client) ListManga(ctx context.Context, page *int, search *string, perPage *int, sort []*anilist.MediaSort, status []*anilist.MediaStatus, genres []*string, tags []*string, averageScoreGreater *int, startDateGreater *string, startDateLesser *string, format *anilist.MediaFormat, countryOfOrigin *string, isAdult *bool, interceptors ...clientv2.RequestInterceptor) (*anilist.ListManga, error) {
	return cached(ctx, cl, BucketListManga, keyOf(page, search, perPage, sort, status, genres, tags, averageScoreGreater, startDateGreater, startDateLesser, format, countryOfOrigin, isAdult), func(ctx context.Context, c anilist.AnilistClient) (*anilist.ListManga, error) {
		return c.ListManga(ctx, page, search, perPage, sort, status, genres, tags, averageScoreGreater, startDateGreater, startDateLesser, format, countryOfOrigin, isAdult, interceptors...)
	}, nil)
}

func (cl *Client) AnimeAiringSchedule(ctx context.Context, ids []*int, season *anilist.MediaSeason, seasonYear *int, previousSeason *anilist.MediaSeason, previousSeasonYear *int, nextSeason *anilist.MediaSeason, nextSeasonYear *int, interceptors ...clientv2.RequestInterceptor) (*anilist.AnimeAiringSchedule, error) {
	return cached(ctx, cl, BucketSchedule, keyOf(ids, season, seasonYear, previousSeason, previousSeasonYear, nextSeason, nextSeasonYear), func(ctx context.Context, c anilist.AnilistClient) (*anilist.AnimeAiringSchedule, error) {
		return c.AnimeAiringSchedule(ctx, ids, season, seasonYear, previousSeason, previousSeasonYear, nextSeason, nextSeasonYear, interceptors...)
	}, nil)
}

func (cl *Client) AnimeAiringScheduleRaw(ctx context.Context, ids []*int, interceptors ...clientv2.RequestInterceptor) (*anilist.AnimeAiringScheduleRaw, error) {
	return cached(ctx, cl, BucketScheduleRaw, keyOf(ids), func(ctx context.Context, c anilist.AnilistClient) (*anilist.AnimeAiringScheduleRaw, error) {
		return c.AnimeAiringScheduleRaw(ctx, ids, interceptors...)
	}, nil)
}

// --- per-user data, list changes and the rest: the per-user cache layer, unchanged ---

func (cl *Client) IsAuthenticated() bool { return cl.up.PerUser.IsAuthenticated() }

func (cl *Client) GetCacheDir() string { return cl.up.PerUser.GetCacheDir() }

func (cl *Client) CustomQuery(body []byte, logger *zerolog.Logger, token ...string) (interface{}, error) {
	return cl.up.PerUser.CustomQuery(body, logger, token...)
}

func (cl *Client) AnimeCollection(ctx context.Context, userName *string, interceptors ...clientv2.RequestInterceptor) (*anilist.AnimeCollection, error) {
	return cl.up.PerUser.AnimeCollection(ctx, userName, interceptors...)
}

func (cl *Client) AnimeCollectionTags(ctx context.Context, userName *string, interceptors ...clientv2.RequestInterceptor) (*anilist.AnimeCollectionTags, error) {
	return cl.up.PerUser.AnimeCollectionTags(ctx, userName, interceptors...)
}

func (cl *Client) AnimeCollectionWithRelations(ctx context.Context, userName *string, interceptors ...clientv2.RequestInterceptor) (*anilist.AnimeCollectionWithRelations, error) {
	return cl.up.PerUser.AnimeCollectionWithRelations(ctx, userName, interceptors...)
}

func (cl *Client) MangaCollection(ctx context.Context, userName *string, interceptors ...clientv2.RequestInterceptor) (*anilist.MangaCollection, error) {
	return cl.up.PerUser.MangaCollection(ctx, userName, interceptors...)
}

func (cl *Client) MangaCollectionTags(ctx context.Context, userName *string, interceptors ...clientv2.RequestInterceptor) (*anilist.MangaCollectionTags, error) {
	return cl.up.PerUser.MangaCollectionTags(ctx, userName, interceptors...)
}

func (cl *Client) UpdateMediaListEntry(ctx context.Context, mediaID *int, status *anilist.MediaListStatus, scoreRaw *int, progress *int, startedAt *anilist.FuzzyDateInput, completedAt *anilist.FuzzyDateInput, interceptors ...clientv2.RequestInterceptor) (*anilist.UpdateMediaListEntry, error) {
	return cl.up.PerUser.UpdateMediaListEntry(ctx, mediaID, status, scoreRaw, progress, startedAt, completedAt, interceptors...)
}

func (cl *Client) UpdateMediaListEntryProgress(ctx context.Context, mediaID *int, progress *int, status *anilist.MediaListStatus, interceptors ...clientv2.RequestInterceptor) (*anilist.UpdateMediaListEntryProgress, error) {
	return cl.up.PerUser.UpdateMediaListEntryProgress(ctx, mediaID, progress, status, interceptors...)
}

func (cl *Client) UpdateMediaListEntryRepeat(ctx context.Context, mediaID *int, repeat *int, interceptors ...clientv2.RequestInterceptor) (*anilist.UpdateMediaListEntryRepeat, error) {
	return cl.up.PerUser.UpdateMediaListEntryRepeat(ctx, mediaID, repeat, interceptors...)
}

func (cl *Client) DeleteEntry(ctx context.Context, mediaListEntryID *int, interceptors ...clientv2.RequestInterceptor) (*anilist.DeleteEntry, error) {
	return cl.up.PerUser.DeleteEntry(ctx, mediaListEntryID, interceptors...)
}

func (cl *Client) ViewerStats(ctx context.Context, interceptors ...clientv2.RequestInterceptor) (*anilist.ViewerStats, error) {
	return cl.up.PerUser.ViewerStats(ctx, interceptors...)
}

func (cl *Client) GetViewer(ctx context.Context, interceptors ...clientv2.RequestInterceptor) (*anilist.GetViewer, error) {
	return cl.up.PerUser.GetViewer(ctx, interceptors...)
}

// ownDeadline reports whether err only says that ctx, the cache's request context, ended
// (Policy.FetchTimeout, or Close).
func ownDeadline(ctx context.Context, err error) bool {
	return err != nil && ctx.Err() != nil && errors.Is(err, ctx.Err())
}
