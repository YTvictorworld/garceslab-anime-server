# Repeated episode searches reuse one request, and rate limits show a clear message (#362)

Date: 2026-12
Files: `internal/torrents/torrent/search.go`, `internal/torrents/torrent/search_upstream.go`, `internal/torrents/torrent/search_errors.go`, `internal/torrents/torrent/repository.go`, `internal/modules/releases/application/autoselect/search.go`, `internal/modules/playback/application/debridstream/client_text.go`, `internal/modules/playback/application/debridstream/start_stream.go`, `internal/modules/playback/contracts/streams.go`, `internal/shared/httpx/coded_error.go`, `internal/shared/httpx/response.go`, `internal/shared/logging/extension_error.go`, `internal/modules/debrid/webapi/debrid.go`, `internal/modules/playback/webapi/torrentstream.go`, `internal/torrentstream/finder.go`, `internal/testmocks/fake_metadata_provider.go`, `docs/features/release-search-requests.md`

## 2026-12 (one search request per episode, rate limits, #362)

- **The search cache keys on what the providers are sent** (`internal/torrents/torrent/search_upstream.go`):
  Seanime's smart-search cache key held the resolution, so auto-select's 1080p, 720p, … searches
  for one episode were separate requests even for a provider that ignores the resolution
  (AIOStreams). The resolution is now in the key only when a provider declares the
  `"resolution"` smart search filter. Identical searches running at the same time share one
  request (a single flight, server-wide), each caller getting its own copy of the torrents (the
  cache-hit path that adds previews now copies them too, instead of changing the cached ones).
  A search cut short is no longer cached as an empty result.
- **Empty results are cached 3 minutes** (`search.go`, `searchMissTTL`; was 1 minute). Errors are
  still never cached.
- **A rate limit pauses the provider for 60 seconds** (`search_upstream.go`): searches for it
  fail at once meanwhile, logged once; auto-select stops at a rate-limited search
  (`internal/modules/releases/application/autoselect/search.go`) instead of trying every
  resolution and the single-episode retry.
- **Provider-neutral client errors** (`search_errors.go`, `client_text.go`, `start_stream.go`,
  `streams.go`, `internal/shared/httpx`): a provider's raw error ("promise rejected: map[…]")
  used to reach clients in `POST /api/v1/torrent/search` (500) and in the debrid stream start
  (its HTTP answer and the `debrid-stream-state` event). Now a rate limit is
  `SEARCH_RATE_LIMITED` (429, `Retry-After`, `retryable: true`, "Too many searches right now.
  Wait a minute and try again."), other provider failures `SEARCH_FAILED`; the stream state
  event gained `errorCode` and `retryable`; the start's HTTP answer goes through the same client
  filter as the event. "No torrents found" is unchanged. See
  [Release search requests](../../docs/features/release-search-requests.md); tests in
  `search_dedupe_test.go`, `autoselect/search_test.go`, `start_search_errors_test.go`,
  `coded_error_test.go`.
- **Review follow-ups** (`search_upstream.go`, `search.go`, `search_errors.go`): the batch flag
  and "best releases" leave the key too when no provider declares them; each caller gets deep
  copies of the torrents (auto-select wrote MagnetLink on torrents shared with the cache, a data
  race); the providers' answer is kept when the shared call ends (no second request in the gap
  before the callers fill the cache); the shared call gives up after 90 seconds and releases its
  key; only `status:429`, `RATE_LIMIT_EXCEEDED` or "Too Many Requests" count as a rate limit.
  An extension's raw error is hidden on the other client paths too (`logging.ClientError`: the
  file chooser routes, torrent streaming's auto-select). Tests in `search_copies_test.go`,
  `search_dedupe_test.go`, `extension_error_test.go`.
