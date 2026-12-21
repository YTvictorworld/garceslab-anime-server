package torrent

import (
	"context"
	"encoding/json"
	"errors"
	extbank "seanime/internal/modules/extensions/application/bank"
	extension "seanime/internal/modules/extensions/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/shared/httpx"
	"seanime/internal/testmocks"
	"seanime/internal/util"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"seanime/internal/catalog/metadata_provider"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime: the upstream search is shared by the whole server (search_upstream.go).

// aiostreamsLikeSettings: smart search that declares only the episode filter (AIOStreams 0.10.3).
var aiostreamsLikeSettings = hibiketorrent.AnimeProviderSettings{
	Type:               hibiketorrent.AnimeProviderTypeMain,
	CanSmartSearch:     true,
	SmartSearchFilters: []hibiketorrent.AnimeProviderSmartSearchFilter{hibiketorrent.AnimeProviderSmartSearchFilterEpisodeNumber},
}

// countingProvider counts its upstream requests; gate, when set, holds each request until closed.
type countingProvider struct {
	settings hibiketorrent.AnimeProviderSettings
	calls    atomic.Int32
	entered  chan struct{}
	gate     chan struct{}

	mu      sync.Mutex
	results []*hibiketorrent.AnimeTorrent
	err     error
}

func (p *countingProvider) set(results []*hibiketorrent.AnimeTorrent, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.results, p.err = results, err
}

func (p *countingProvider) answer() ([]*hibiketorrent.AnimeTorrent, error) {
	p.calls.Add(1)
	if p.entered != nil {
		p.entered <- struct{}{}
	}
	if p.gate != nil {
		<-p.gate
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return cloneTorrents(p.results), p.err
}

func (p *countingProvider) Search(hibiketorrent.AnimeSearchOptions) ([]*hibiketorrent.AnimeTorrent, error) {
	return p.answer()
}
func (p *countingProvider) SmartSearch(hibiketorrent.AnimeSmartSearchOptions) ([]*hibiketorrent.AnimeTorrent, error) {
	return p.answer()
}
func (p *countingProvider) GetTorrentInfoHash(t *hibiketorrent.AnimeTorrent) (string, error) {
	return t.InfoHash, nil
}
func (p *countingProvider) GetTorrentMagnetLink(*hibiketorrent.AnimeTorrent) (string, error) {
	return "", nil
}
func (p *countingProvider) GetLatest() ([]*hibiketorrent.AnimeTorrent, error) { return nil, nil }
func (p *countingProvider) GetSettings() hibiketorrent.AnimeProviderSettings  { return p.settings }

func newCountingRepo(t *testing.T, provider *countingProvider) *Repository {
	t.Helper()
	metadataCache.Clear()
	var bank extension.UnifiedBank = extbank.NewStandalone()
	bank.Set("main", extension.NewAnimeTorrentProviderExtension(&extension.Extension{
		ID: "main", Name: "main", Version: "1.0.0", ManifestURI: "builtin",
		Language: extension.LanguageGo, Type: extension.TypeAnimeTorrentProvider,
	}, provider))
	repo := NewRepository(&NewRepositoryOptions{
		Logger:              new(zerolog.Nop()),
		MetadataProviderRef: util.NewRef[metadata_provider.Provider](testmocks.NewFakeMetadataProviderBuilder().Build()),
		ExtensionBankRef:    util.NewRef(bank),
	})
	repo.SetSettings(&RepositorySettings{DefaultAnimeProvider: "main"})
	return repo
}

func episodeSearch(episode int, resolution string) AnimeSearchOptions {
	return AnimeSearchOptions{
		Provider:      "main",
		Type:          AnimeSearchTypeSmart,
		Media:         testmocks.NewBaseAnimeBuilder(210482, "Example Show").WithEpisodes(24).Build(),
		EpisodeNumber: episode,
		Resolution:    resolution,
	}
}

var autoSelectResolutions = []string{"1080p", "720p", "480p", ""}

// The TV's four resolution searches for one episode of a show without releases: one upstream
// request; a repeat within the cache time: none; another episode: its own request.
func TestResolutionIgnoredSearchesShareOneUpstreamCall(t *testing.T) {
	provider := &countingProvider{settings: aiostreamsLikeSettings}
	repo := newCountingRepo(t, provider)

	for _, res := range autoSelectResolutions {
		data, err := repo.SearchAnime(context.Background(), episodeSearch(1, res))
		require.NoError(t, err)
		require.Empty(t, data.Torrents)
	}
	require.EqualValues(t, 1, provider.calls.Load())

	for _, res := range autoSelectResolutions {
		_, err := repo.SearchAnime(context.Background(), episodeSearch(1, res))
		require.NoError(t, err)
	}
	require.EqualValues(t, 1, provider.calls.Load(), "the empty result is cached")

	for _, res := range autoSelectResolutions {
		_, err := repo.SearchAnime(context.Background(), episodeSearch(2, res))
		require.NoError(t, err)
	}
	require.EqualValues(t, 2, provider.calls.Load(), "another episode is another request")

	// batch and best releases aren't declared either: the same request
	opts := episodeSearch(2, "1080p")
	opts.Batch = true
	opts.BestReleases = true
	_, err := repo.SearchAnime(context.Background(), opts)
	require.NoError(t, err)
	require.EqualValues(t, 2, provider.calls.Load(), "batch and best releases are ignored by this provider")
}

// A provider that declares the batch filter keeps batch and single-episode searches apart.
func TestBatchFilteringProviderKeepsBatchInKey(t *testing.T) {
	settings := aiostreamsLikeSettings
	settings.SmartSearchFilters = append(settings.SmartSearchFilters, hibiketorrent.AnimeProviderSmartSearchFilterBatch)
	provider := &countingProvider{settings: settings}
	repo := newCountingRepo(t, provider)

	for _, batch := range []bool{true, false} {
		for _, res := range autoSelectResolutions {
			opts := episodeSearch(1, res)
			opts.Batch = batch
			_, err := repo.SearchAnime(context.Background(), opts)
			require.NoError(t, err)
		}
	}
	require.EqualValues(t, 2, provider.calls.Load())
}

// A provider whose smart search filters by resolution keeps one request per resolution.
func TestResolutionFilteringProviderKeepsResolutionInKey(t *testing.T) {
	settings := aiostreamsLikeSettings
	settings.SmartSearchFilters = append(settings.SmartSearchFilters, hibiketorrent.AnimeProviderSmartSearchFilterResolution)
	provider := &countingProvider{settings: settings}
	repo := newCountingRepo(t, provider)

	for _, res := range autoSelectResolutions {
		_, err := repo.SearchAnime(context.Background(), episodeSearch(1, res))
		require.NoError(t, err)
	}
	require.EqualValues(t, len(autoSelectResolutions), provider.calls.Load())
}

// Two devices (any profiles) searching the same episode at the same time: one upstream request,
// both get the result, each its own copy of the torrents.
func TestConcurrentIdenticalSearchesShareOneUpstreamCall(t *testing.T) {
	provider := &countingProvider{
		settings: aiostreamsLikeSettings,
		entered:  make(chan struct{}, 4),
		gate:     make(chan struct{}),
	}
	provider.set([]*hibiketorrent.AnimeTorrent{{Name: "[G] Example Show - 03 (1080p).mkv", InfoHash: "h3", Seeders: 3}}, nil)
	repo := newCountingRepo(t, provider)

	results := make([]*SearchData, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	search := func(i int, res string) {
		defer wg.Done()
		results[i], errs[i] = repo.SearchAnime(context.Background(), episodeSearch(3, res))
	}
	wg.Add(2)
	go search(0, "1080p")
	<-provider.entered // the first device's request is upstream
	go search(1, "720p")
	time.Sleep(100 * time.Millisecond) // without the single flight, the second would be upstream too
	close(provider.gate)
	wg.Wait()

	require.EqualValues(t, 1, provider.calls.Load())
	for i := range results {
		require.NoError(t, errs[i])
		require.Len(t, results[i].Torrents, 1)
		require.Len(t, results[i].Previews, 1)
	}
	require.NotSame(t, results[0].Torrents[0], results[1].Torrents[0])
}

// After a 429 the provider isn't asked again for the cooldown, by any search; SEARCH_RATE_LIMITED
// comes back at once with the time left. Errors aren't cached: after the cooldown it is asked again.
func TestRateLimitCooldown(t *testing.T) {
	provider := &countingProvider{settings: aiostreamsLikeSettings}
	provider.set(nil, errors.New("promise rejected: map[code:RATE_LIMIT_EXCEEDED detail:<nil> issues:<nil> name:APIError status:429]"))
	repo := newCountingRepo(t, provider)
	var clockMu sync.Mutex
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	repo.now = func() time.Time { clockMu.Lock(); defer clockMu.Unlock(); return now }
	advance := func(d time.Duration) { clockMu.Lock(); now = now.Add(d); clockMu.Unlock() }

	_, err := repo.SearchAnime(context.Background(), episodeSearch(1, "1080p"))
	require.True(t, IsSearchRateLimited(err))
	require.EqualError(t, err, SearchRateLimitedText)
	require.EqualValues(t, 1, provider.calls.Load())

	advance(20 * time.Second)
	_, err = repo.SearchAnime(context.Background(), episodeSearch(2, "720p"))
	require.True(t, IsSearchRateLimited(err))
	var se *SearchError
	require.ErrorAs(t, err, &se)
	require.Equal(t, 40*time.Second, se.RetryAfter)
	require.Equal(t, 40, se.RetryAfterSeconds())
	require.EqualValues(t, 1, provider.calls.Load(), "no request during the cooldown")

	advance(41 * time.Second)
	provider.set([]*hibiketorrent.AnimeTorrent{{Name: "[G] Example Show - 01 (1080p).mkv", InfoHash: "h1"}}, nil)
	data, err := repo.SearchAnime(context.Background(), episodeSearch(1, "1080p"))
	require.NoError(t, err)
	require.Len(t, data.Torrents, 1)
	require.EqualValues(t, 2, provider.calls.Load(), "the error wasn't cached")
}

// Any other provider failure: a fixed provider-neutral text, the raw error only in the chain,
// never cached.
func TestProviderFailureIsNeutralAndNotCached(t *testing.T) {
	raw := errors.New("promise rejected: map[code:INTERNAL_ERROR name:APIError status:500 url:https://aio.example/api]")
	provider := &countingProvider{settings: aiostreamsLikeSettings}
	provider.set(nil, raw)
	repo := newCountingRepo(t, provider)

	_, err := repo.SearchAnime(context.Background(), episodeSearch(1, "1080p"))
	require.ErrorIs(t, err, raw)
	require.EqualError(t, err, SearchFailedText)
	require.False(t, IsSearchRateLimited(err))

	_, err = repo.SearchAnime(context.Background(), episodeSearch(1, "1080p"))
	require.Error(t, err)
	require.EqualValues(t, 2, provider.calls.Load())
}

// What a client reads: the structured error, no raw dump, no provider name.
func TestSearchErrorClientAnswer(t *testing.T) {
	for _, raw := range []string{
		"promise rejected: map[code:RATE_LIMIT_EXCEEDED detail:<nil> issues:<nil> name:APIError status:429]",
		"AIOStreams: 429 Too Many Requests",
		"promise rejected: map[code:RATE_LIMIT_EXCEEDED]",
		"promise rejected: map[name:APIError status: 429]",
	} {
		body, err := json.Marshal(httpx.ErrorResponse(clientSearchError(errors.New(raw))))
		require.NoError(t, err)
		require.JSONEq(t, `{"error":"Too many searches right now. Wait a minute and try again.","errorCode":"SEARCH_RATE_LIMITED","retryable":true,"details":{"retryAfterSeconds":60}}`, string(body), raw)
		require.Equal(t, 429, httpx.StatusCodeForError(clientSearchError(errors.New(raw))))
	}

	body, err := json.Marshal(httpx.ErrorResponse(clientSearchError(errors.New("promise rejected: map[name:AIOStreams status:500]"))))
	require.NoError(t, err)
	require.JSONEq(t, `{"error":"The release search failed. Try again in a moment.","errorCode":"SEARCH_FAILED","retryable":true}`, string(body))
	require.False(t, strings.Contains(string(body), "AIOStreams"))
	require.Equal(t, 500, httpx.StatusCodeForError(clientSearchError(errors.New("x"))))
}

// An empty result is cached a few minutes (repeated starts of an episode without releases).
func TestEmptyResultCacheTime(t *testing.T) {
	require.GreaterOrEqual(t, searchMissTTL, 2*time.Minute)
	require.LessOrEqual(t, searchMissTTL, 5*time.Minute)
}

// Only a real rate limit counts (#363 review): a 429 inside an id, a "rate limit" word or a
// status that only starts with 429 is another failure, and doesn't start the cooldown.
func TestRateLimitDetectionFalsePositives(t *testing.T) {
	for _, raw := range []string{
		"promise rejected: map[code:NOT_FOUND detail:no entry for anilist:429 name:APIError status:404]",
		"Expected JSON response but got text/html response of 404 Not Found (id 429)",
		"the rate limiter config is invalid",
		"promise rejected: map[status:4290]",
	} {
		require.False(t, isRateLimitError(errors.New(raw)), raw)
		require.EqualError(t, clientSearchError(errors.New(raw)), SearchFailedText, raw)
	}

	provider := &countingProvider{settings: aiostreamsLikeSettings}
	provider.set(nil, errors.New("promise rejected: map[code:NOT_FOUND detail:anilist:429 name:APIError status:404]"))
	repo := newCountingRepo(t, provider)
	_, err := repo.SearchAnime(context.Background(), episodeSearch(1, ""))
	require.False(t, IsSearchRateLimited(err))
	_, err = repo.SearchAnime(context.Background(), episodeSearch(2, ""))
	require.False(t, IsSearchRateLimited(err))
	require.EqualValues(t, 2, provider.calls.Load(), "no cooldown after a 404")
}

// A provider call that never returns (#363 review: a goja promise that never settles) must not
// hold the search key forever: the waiters get an error after the timeout, and the next search
// asks the provider again instead of joining the stuck call.
func TestHangingProviderTimesOut(t *testing.T) {
	provider := &countingProvider{settings: aiostreamsLikeSettings, gate: make(chan struct{})}
	defer close(provider.gate)
	repo := newCountingRepo(t, provider)
	repo.upstreamTimeout = 50 * time.Millisecond

	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, err := repo.SearchAnime(context.Background(), episodeSearch(1, "1080p"))
			errs <- err
		}()
	}
	for i := 0; i < 2; i++ {
		select {
		case err := <-errs:
			require.ErrorIs(t, err, errUpstreamTimeout)
			require.EqualError(t, err, SearchFailedText)
		case <-time.After(5 * time.Second):
			t.Fatal("a search waited for the hanging provider")
		}
	}
	require.EqualValues(t, 1, provider.calls.Load())

	_, err := repo.SearchAnime(context.Background(), episodeSearch(1, "1080p"))
	require.ErrorIs(t, err, errUpstreamTimeout)
	require.EqualValues(t, 2, provider.calls.Load(), "the key was released: a new request")
}
