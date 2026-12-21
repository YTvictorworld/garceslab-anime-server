# Release search requests and rate limits
<!-- summary: How the server shares one search request between resolutions, devices and profiles, caches empty results, pauses after a rate limit, and the SEARCH_RATE_LIMITED error clients get -->

Every episode start searches the releases of the episode: the TV asks once per auto-select
resolution (1080p, 720p, …), then auto-select searches again (batch and single episode, per
resolution). Before, each of these could be its own request to the search service, even when
they were the same request, and after a few starts in a row the service answered "too many
requests" (#362). The raw error then reached the TV:
`Failed to select best torrent, promise rejected: map[code:RATE_LIMIT_EXCEEDED … status:429]`.

## One request per episode, for the whole server

A search is sent to the torrent providers (extensions such as AIOStreams). What a provider is
sent depends only on the search, never on who asked: the client, the device and the profile
don't matter, and the profile's own choices (auto-select profile, subtitle languages, …) are
applied to the shared result afterwards. So the server shares searches between everyone:

- **The cache key is what the providers are sent**: the providers, the media, the episode, the
  batch flag, the search type, the query and "best releases". The **resolution** is part of it
  only when a provider's smart search filters by resolution, which a provider declares in its
  settings (`smartSearchFilters` contains `"resolution"`). AIOStreams declares only
  `"episodeNumber"`, so the four resolution searches of one episode are one request.
- **Identical searches at the same time share one request** (a single flight): two devices, or
  the TV and auto-select, starting the same episode together make one request and both get the
  answer.
- **An empty result is cached for 3 minutes** (it was 1 minute): starting an episode without
  releases again and again doesn't ask the service each time. Results with releases keep their
  cache times (5 minutes for an airing show, 30 minutes otherwise).
- **Errors are never cached**: the next search asks again (after the cooldown below, for a rate
  limit). A search cut short (the client went away) is not cached as "nothing found" either.

A search marked "fresh" (the episode availability check) skips the cache but still joins an
identical search in flight.

## After a rate limit

When a provider answers "too many requests" (HTTP 429, `RATE_LIMIT_EXCEEDED`, "rate limit",
"Too Many Requests"), the server stops asking that provider for **60 seconds**, for every client,
device and profile. Searches for it fail at once with `SEARCH_RATE_LIMITED` meanwhile; cached
results are still served. The server log says it once per cooldown (a warning with the provider
and its raw error). Auto-select stops at the first rate-limited search: it doesn't try the other
resolutions or the single-episode search after the batch one.

## What clients get

Clients never get the extension's raw error, and the provider is never named.

| Case | Where | What |
|---|---|---|
| Rate limited (or cooling down) | `POST /api/v1/torrent/search`, `POST /api/v1/debrid/stream/start` | status 429, header `Retry-After: <seconds>`, body below |
| | `debrid-stream-state` event, status `"failed"` | `message`, `errorCode`, `retryable` as below |
| The provider failed otherwise | `POST /api/v1/torrent/search` (500) | `errorCode: "SEARCH_FAILED"`, `retryable: true`, `error: "The release search failed. Try again in a moment."` |
| No release found | stream start | unchanged: `no torrents found…`, without `errorCode` |
| No release found | `POST /api/v1/torrent/search` | unchanged: 200 with no torrents |

The rate-limit answer:

```json
{
  "error": "Too many searches right now. Wait a minute and try again.",
  "errorCode": "SEARCH_RATE_LIMITED",
  "retryable": true,
  "details": { "retryAfterSeconds": 60 }
}
```

`details.retryAfterSeconds` (and `Retry-After`) is the time left in the cooldown. The stream
state event:

```json
{
  "status": "failed",
  "torrentName": "-",
  "message": "Too many searches right now. Wait a minute and try again.",
  "errorCode": "SEARCH_RATE_LIMITED",
  "retryable": true
}
```

The "no release found" failure keeps its texts without a code on purpose: the TV's "couldn't find
this episode" card matches `no torrents found` when the answer has no `errorCode`. Any other
failure of a stream start whose text is an extension's raw rejection (`promise rejected: …`) shows
"The release source returned an error. Try again in a moment." instead; the server log keeps the
detail. The fields follow the structured errors of #14 (see
[File chooser errors](file-chooser-errors.md)).

## Where it is

- The cache key, the single flight and the cooldown: `internal/torrents/torrent/search_upstream.go`;
  the empty-result cache time: `searchMissTTL` in `search.go`; the client errors:
  `search_errors.go`.
- Auto-select stopping at a rate limit: `internal/modules/releases/application/autoselect/search.go`.
- The stream start's failed state and HTTP answer:
  `internal/modules/playback/application/debridstream/client_text.go` (`failedState`,
  `startError`, the raw-rejection filter), used in `start_stream.go`; the event's fields:
  `StreamState` in `internal/modules/playback/contracts/streams.go`.
- `Retry-After`: `RetryAfterCoded` in `internal/shared/httpx/coded_error.go`.
- Tests: `internal/torrents/torrent/search_dedupe_test.go` (4 resolutions → 1 request, repeat → 0,
  another episode → 1, two devices at once → 1, the cooldown with a fake clock, errors not
  cached, the JSON answers), `autoselect/search_test.go`
  (`TestSearchFromProvider_ResolutionIgnoredOneUpstreamCall`,
  `TestSearchFromProvider_RateLimitStops`), `debridstream/start_search_errors_test.go` (the
  start's answer and event, the unchanged "no torrents found"), `httpx/coded_error_test.go`
  (`TestErrorWritesRetryAfter`).
