package torrent

import (
	"context"
	"errors"
	"fmt"
	extension "seanime/internal/modules/extensions/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/util"
	"slices"
	"sync"
	"time"
)

// Garceslab Anime: asking the torrent providers (the "upstream" search), shared by the whole
// server. A search's upstream request depends only on the providers and on what they read
// (media, episode, search type, query; resolution, batch and best releases only for a provider
// whose smart search declares them), never on the client, device or profile that asked: the
// auto-select profile, languages and the rest are applied to the shared result afterwards.
//
//   - The cache key (animeSearchCacheKey) leaves out the resolution, the batch flag and "best
//     releases" when no provider's smart search declares them: auto-select asking for 1080p,
//     720p, … of one episode, batch or not, is one upstream request.
//   - Identical searches running at the same time share one upstream request (searchFlight).
//   - A provider that answered "too many requests" is not asked again for a minute
//     (searchRateLimitCooldown); searches for it fail at once with SEARCH_RATE_LIMITED.

// animeSearchCacheKey is the key of a search in its providers' cache and in the single flight:
// what the providers read. "" for a search type without a cache (none given). The query is
// always part of it; the resolution, the batch flag and "best releases" only when one of the
// providers' smart search declares that filter (smartSearchFilters): a provider that doesn't
// declare one is sent the value but ignores it (AIOStreams declares only "episodeNumber"), so
// auto-select's batch and single-episode searches for 1080p, 720p, … of one episode are one
// upstream request.
func animeSearchCacheKey(opts AnimeSearchOptions, providers []extension.AnimeTorrentProviderExtension) string {
	switch opts.Type {
	case AnimeSearchTypeSmart:
		resolution := ""
		if providersUseSmartFilter(providers, hibiketorrent.AnimeProviderSmartSearchFilterResolution) {
			resolution = opts.Resolution
		}
		bestReleases := false
		if providersUseSmartFilter(providers, hibiketorrent.AnimeProviderSmartSearchFilterBestReleases) {
			bestReleases = opts.BestReleases
		}
		batch := false
		if providersUseSmartFilter(providers, hibiketorrent.AnimeProviderSmartSearchFilterBatch) {
			batch = opts.Batch
		}
		return fmt.Sprintf("m%d-%s-%d-%s-%t-%t", opts.Media.GetID(), opts.Query, opts.EpisodeNumber, resolution, bestReleases, batch)
	case AnimeSearchTypeSimple:
		return fmt.Sprintf("s%d-%s", opts.Media.GetID(), opts.Query)
	}
	return ""
}

// providersUseSmartFilter reports whether one of the providers' smart search declares the
// filter in its settings' smartSearchFilters.
func providersUseSmartFilter(providers []extension.AnimeTorrentProviderExtension, filter hibiketorrent.AnimeProviderSmartSearchFilter) bool {
	for _, provider := range providers {
		settings := provider.GetProvider().GetSettings()
		if settings.CanSmartSearch && slices.Contains(settings.SmartSearchFilters, filter) {
			return true
		}
	}
	return false
}

// defaultUpstreamTimeout is how long a search waits for its providers (Repository.upstreamTimeout).
const defaultUpstreamTimeout = 90 * time.Second

// errUpstreamTimeout is the cause of a search whose providers didn't answer in time.
var errUpstreamTimeout = errors.New("the torrent providers did not answer in time")

// upstreamSearch is what the providers' search needs besides the options.
type upstreamSearch struct {
	providers  []extension.AnimeTorrentProviderExtension
	opts       AnimeSearchOptions
	queryMedia hibiketorrent.Media
	anidbAID   int
	anidbEID   int
}

// fetchProviderTorrents asks the providers, or joins the identical search already running
// (flightKey; "" runs its own). The caller gets its own copy of the torrents: later steps
// (previews) fill in their fields. A caller that gives up (ctx) stops waiting; the shared
// request goes on for the others.
func (r *Repository) fetchProviderTorrents(ctx context.Context, flightKey string, fresh bool, s upstreamSearch) ([]*hibiketorrent.AnimeTorrent, error) {
	if flightKey == "" {
		return r.searchProviders(ctx, s)
	}
	// The providers' answer is kept as soon as the shared call ends (upstreamResults), before
	// the key is released: a search arriving after the call but before its callers have filled
	// the result cache reuses it instead of asking again. It is read only inside the flight:
	// a check before joining could miss the answer and then join after the key was released
	// (a second request; CI caught it under -race).
	ch := r.searchFlight.DoChan(flightKey, func() (ret any, err error) {
		// A panic here would be re-raised by singleflight on its own goroutine (and stop the
		// server): turn it into the search's error, as searchAnime's recover does.
		defer util.HandlePanicInModuleWithError("torrents/torrent/fetchProviderTorrents", &err)
		// Stored before a previous identical call released the key, so always seen here.
		if !fresh {
			if cached, ok := r.upstreamResults.Get(flightKey); ok {
				return cached, nil
			}
		}
		// Not tied to the first caller's request: the others wait for the same answer. It still
		// ends after upstreamTimeout (searchProviders): an extension call can't be cancelled
		// and may never return, which would hold the key and every later search on it.
		torrents, err := r.searchProviders(context.WithoutCancel(ctx), s)
		if errors.Is(err, errUpstreamTimeout) {
			r.searchFlight.Forget(flightKey)
		}
		if err != nil {
			return nil, err // errors are never kept
		}
		r.upstreamResults.SetT(flightKey, torrents, upstreamResultsTTL(torrents, s.opts))
		return torrents, nil
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		torrents, _ := res.Val.([]*hibiketorrent.AnimeTorrent)
		return copyTorrents(torrents), nil
	}
}

// searchProviders asks every provider at once; the first one's error fails the search (the
// others are extras), as a provider-neutral SearchError.
func (r *Repository) searchProviders(ctx context.Context, s upstreamSearch) ([]*hibiketorrent.AnimeTorrent, error) {
	opts := s.opts
	wg := sync.WaitGroup{}
	wg.Add(len(s.providers))
	providerResults := make([][]*hibiketorrent.AnimeTorrent, len(s.providers))
	providerErrors := make([]error, len(s.providers))
	for i, provider := range s.providers {
		go func(i int, provider extension.AnimeTorrentProviderExtension) {
			defer util.HandlePanicInModuleThen("torrents/torrent/SearchAnime", func() {})
			defer wg.Done()

			isMain := i == 0
			r.logger.Debug().Str("provider", provider.GetID()).Str("type", string(opts.Type)).Str("query", opts.Query).Msg("torrent search: Searching for anime torrents")

			canSmartSearch := provider.GetProvider().GetSettings().CanSmartSearch
			searchType := opts.Type
			query := opts.Query
			if isMain && opts.Type == AnimeSearchTypeSmart && !canSmartSearch {
				providerErrors[i] = fmt.Errorf("provider %s does not support smart search", provider.GetID())
				return
			}
			if !isMain && opts.Type == AnimeSearchTypeSmart && !canSmartSearch {
				searchType = AnimeSearchTypeSimple
			}
			if searchType == AnimeSearchTypeSimple && opts.Query == "" {
				query = util.CleanMediaTitle(opts.Media.GetRomajiTitleSafe())
			}

			if searchType != AnimeSearchTypeSmart && searchType != AnimeSearchTypeSimple {
				return
			}
			select {
			case <-ctx.Done():
				return
			default:
			}
			if wait := r.rateLimitWait(provider.GetID()); wait > 0 {
				r.logger.Debug().Str("provider", provider.GetID()).Dur("wait", wait).Msg("torrent search: Provider is rate limited, not asking it")
				providerErrors[i] = newSearchRateLimitedError(fmt.Errorf("provider %s is cooling down after a rate limit", provider.GetID()), wait)
				return
			}

			var res []*hibiketorrent.AnimeTorrent
			var err error
			if searchType == AnimeSearchTypeSmart {
				res, err = provider.GetProvider().SmartSearch(hibiketorrent.AnimeSmartSearchOptions{
					Media:         s.queryMedia,
					Query:         opts.Query,
					Batch:         opts.Batch,
					EpisodeNumber: opts.EpisodeNumber,
					Resolution:    opts.Resolution,
					AnidbAID:      s.anidbAID,
					AnidbEID:      s.anidbEID,
					BestReleases:  opts.BestReleases,
				})
			} else {
				res, err = provider.GetProvider().Search(hibiketorrent.AnimeSearchOptions{
					Media: s.queryMedia,
					Query: query,
				})
			}
			if err != nil {
				providerErrors[i] = r.providerSearchError(provider.GetID(), err)
				return
			}

			r.logger.Debug().Str("provider", provider.GetID()).Int("found", len(res)).Msg("torrent search: Found torrents")
			providerResults[i] = res
		}(i, provider)
	}
	// Garceslab Anime: wait at most upstreamTimeout. The extension calls ignore ctx (a goja
	// promise that never settles, an exhausted VM pool), so the goroutines are left to finish
	// on their own; their results are dropped.
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	timer := time.NewTimer(r.upstreamTimeout)
	defer timer.Stop()
	select {
	case <-done:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		r.logger.Warn().Str("provider", s.providers[0].GetID()).Dur("timeout", r.upstreamTimeout).Msg("torrent search: Provider search timed out")
		return nil, &SearchError{Code: ErrorCodeSearchFailed, Message: SearchFailedText, Err: errUpstreamTimeout}
	}

	if providerErrors[0] != nil {
		return nil, providerErrors[0]
	}
	// A search cut short is not an empty result (it would be cached as "nothing found").
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var torrents []*hibiketorrent.AnimeTorrent
	for i, res := range providerResults {
		for _, t := range res {
			if t == nil {
				continue
			}
			if t.Provider == "" {
				t.Provider = s.providers[i].GetID()
			}
			torrents = append(torrents, t)
		}
	}
	return torrents, nil
}

// providerSearchError logs a provider's raw error (the server log may name it) and returns what
// clients read; a rate limit starts the provider's cooldown, logged once per cooldown.
func (r *Repository) providerSearchError(providerID string, err error) error {
	if !isRateLimitError(err) {
		r.logger.Warn().Str("provider", providerID).Err(err).Msg("torrent search: Provider search failed")
		return clientSearchError(err)
	}
	if r.startRateLimitCooldown(providerID) {
		r.logger.Warn().Str("provider", providerID).Err(err).Dur("cooldown", searchRateLimitCooldown).
			Msg("torrent search: Provider rate limited the server, pausing its searches")
	}
	return newSearchRateLimitedError(err, searchRateLimitCooldown)
}

// rateLimitWait is how long the provider is still cooling down (0: it may be asked).
func (r *Repository) rateLimitWait(providerID string) time.Duration {
	r.rateLimitMu.Lock()
	defer r.rateLimitMu.Unlock()
	until, ok := r.rateLimitedUntil[providerID]
	if !ok {
		return 0
	}
	wait := until.Sub(r.now())
	if wait <= 0 {
		delete(r.rateLimitedUntil, providerID)
		return 0
	}
	return wait
}

// startRateLimitCooldown starts (or extends) the provider's cooldown; true when it wasn't
// cooling down already (the caller logs it then, once).
func (r *Repository) startRateLimitCooldown(providerID string) bool {
	r.rateLimitMu.Lock()
	defer r.rateLimitMu.Unlock()
	now := r.now()
	until, ok := r.rateLimitedUntil[providerID]
	r.rateLimitedUntil[providerID] = now.Add(searchRateLimitCooldown)
	return !ok || !until.After(now)
}

// upstreamResultsTTL keeps the providers' answer as long as the search cache keeps the result
// (searchCacheTTL without previews): empty for searchMissTTL, an airing show's for
// releasingSearchTTL, others longer.
func upstreamResultsTTL(torrents []*hibiketorrent.AnimeTorrent, opts AnimeSearchOptions) time.Duration {
	opts.SkipPreviews = true
	return searchCacheTTL(&SearchData{Torrents: torrents}, opts)
}

// copyTorrents copies each torrent, so a caller can change its copies' fields without racing
// another caller or the cache.
func copyTorrents(in []*hibiketorrent.AnimeTorrent) []*hibiketorrent.AnimeTorrent {
	if in == nil {
		return nil
	}
	out := make([]*hibiketorrent.AnimeTorrent, 0, len(in))
	for _, t := range in {
		if t == nil {
			continue
		}
		c := *t
		out = append(out, &c)
	}
	return out
}

// cloneSearchData is the copy of a search result a caller gets: its own torrents (callers such
// as auto-select write their MagnetLink), the previews pointing to those copies. The torrent
// metadata, the anime metadata and the previews' episodes are only read, so they are shared.
func cloneSearchData(data *SearchData) *SearchData {
	if data == nil {
		return nil
	}
	ret := new(*data)
	copies := make(map[*hibiketorrent.AnimeTorrent]*hibiketorrent.AnimeTorrent, len(data.Torrents))
	if data.Torrents != nil {
		ret.Torrents = make([]*hibiketorrent.AnimeTorrent, 0, len(data.Torrents))
		for _, t := range data.Torrents {
			if t == nil {
				continue
			}
			c := new(*t)
			copies[t] = c
			ret.Torrents = append(ret.Torrents, c)
		}
	}
	if data.Previews != nil {
		ret.Previews = make([]*Preview, 0, len(data.Previews))
		for _, p := range data.Previews {
			if p == nil {
				continue
			}
			cp := new(*p)
			if p.Torrent != nil {
				if c, ok := copies[p.Torrent]; ok {
					cp.Torrent = c
				} else {
					cp.Torrent = new(*p.Torrent)
				}
			}
			ret.Previews = append(ret.Previews, cp)
		}
	}
	return ret
}
