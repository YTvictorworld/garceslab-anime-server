# Debrid stream start: steps and timings
<!-- summary: What a debrid stream start does step by step, file lists from TorBox's cache, file IDs, and the per-step timing log line -->

What happens between pressing play on a debrid (TorBox) episode and the TV getting the stream
link, how long each step should take, and the log line that shows it. Background: issue #43,
where a first play of *Dragon Ball Super* took about 48 s.

## Steps

| Step | What it does | Typical time |
|---|---|---|
| search | the torrent providers' search (AIOStreams, …); cached per query for repeat plays, one request per episode for every resolution, device and profile (see [Release search requests](../features/release-search-requests.md)) | depends on the slowest provider (see below) |
| cache check | one batched TorBox `checkcached` call for every search result, **with file lists** | < 1 s |
| file list | the file list of each candidate, from the cache check's answer (in memory) | ~0 ms |
| analyze | parsing the file names and picking the episode's file (#37 rules, #39 season guard) | < 0.5 s |
| probe | subtitle-aware step: reading the MKV header of up to 4 cached candidates, up to 8 s each, a slow one side by side with the next ([subtitle-autoselect.md](../features/subtitle-autoselect.md#limits)) | 2–5 s, at most 10 s (15 s when nothing has the first preferred language) |
| add | adding the chosen torrent to the TorBox account (already there when the probe kept it) | < 1 s |
| link | waiting until TorBox marks it ready, then the download link | 1–2 s for a cached torrent |

Target: a cached release with a cached search starts in about 5 s; a first play takes the
search time plus about 5 s.

## Waiting for a release that isn't cached (#54)

Any uncached torrent (for example when nothing cached was found) is added and the link step
waits until TorBox has downloaded it, showing "Downloading torrent: N%", without a limit, as
in Seanime.

With the profile's "Wait for the release with my language", auto-select may pick an uncached
release for its subtitle language and hands over the best cached release as a fallback. The
link step then shows "Downloading the Spanish release… N%" and gives up
after `SEANIME_AUTOSELECT_LANGUAGE_WAIT` (default 3 min) or 45 s without progress: it adds the
fallback, streams it ("Spanish release not ready, starting another release…") and logs why.
The `linkMs` of the timing line then includes the wait. Details:
[subtitle-autoselect.md](../features/subtitle-autoselect.md#releases-that-arent-ready-yet).

## Where the time went before (#43)

The 31 s between `autoselect > Checking debrid info for …` and `Selected debrid file` had two
causes:

1. **The torrent analyzer fetched the whole AniList prequel/sequel tree on every analysis.**
   Auto-select always forces the media (it already knows which anime it is), so the matcher's
   result was overwritten anyway, but the tree fetch still made one AniList request per related
   entry, behind a fresh rate limiter of 5 requests per 10 s. A long franchise has many entries:
   in the regression test, a 12-entry sequel chain takes 20 s with an in-memory AniList client,
   before any network latency. It ran again for every candidate the probe resolved. With a
   forced media the analyzer now skips the tree and the matcher; the hydrator still makes its
   single request for the media itself.
2. **The file list lookup could fall through to TorBox's `torrentinfo` endpoint**, which reads the
   metadata from the BitTorrent swarm ("expect it to take some time", TorBox API reference) and
   was given 15 s by TorBox and 30 s by the HTTP client. It now comes from the cache check (next
   section) and `torrentinfo` is only a short fallback.

## File lists from TorBox's cache

TorBox's `GET /v1/api/torrents/checkcached` takes up to about 100 comma-separated hashes and
returns **only the cached ones**. With `format=list&list_files=true`, each one comes with its
files (`id`, `name`, `size`, `short_name`, `mimetype`). Source: TorBox's official OpenAPI spec
(the one the official SDKs are generated from, `api/openapi.yaml` in `TorBox-App/torbox-sdk-go`)
and TorBox's `ai-skills` API guide, which also says not to use `torrentinfo` to check the cache.

`internal/modules/debrid/infrastructure/torbox/file_list.go`:

- The instant-availability check (run on every search result to rank cached releases first)
  already called `checkcached` with `list_files=true`; its answers are now kept **per info hash**
  (case-insensitive) for 30 minutes, and "not cached" for 2 minutes, at most 4000 entries.
- `GetTorrentInfo` answers from that memory. A hash it doesn't know gets one `checkcached` call.
  Only a hash TorBox has no cache for goes to `torrentinfo`, with `timeout=8` (seconds of swarm
  lookup), `use_cache_lookup=true`, and a 10 s limit on the whole request.
- The candidate check, the probe's candidates, the final add and the link all reuse the same
  entry.

### File IDs

A debrid file's ID (`TorrentItemFile.ID`, which auto-select returns and the stream start passes
on) is now the file's **path in the torrent** (`Show/Season 1/01.mkv`), not its base name, so two
files with the same name in different folders stay distinct. When the torrent is added, the ID is
mapped to TorBox's file id in `mylist` **by path** (either side may lack the torrent's root
folder), then by base name, with the size from the cached list breaking ties. The position of a
file is never used: the order can differ between `checkcached`, `torrentinfo` and `mylist`.
Older callers that pass a base name still work.

## Probe and concurrency

The track probe is not run concurrently with the add and link steps, on purpose:

- Its result decides **which** torrent is added and linked (a candidate with the profile's
  subtitle or dub language can replace the name-based choice), so the add can't start before it
  ends without sometimes adding the wrong torrent.
- The probe already adds the chosen torrent to the account (only if cached) to read its header,
  and removes it again if another candidate wins. A speculative add running at the same time
  would race with that and could leave an extra torrent in the account, or have it removed under
  the stream.

What changed instead: its candidates' file lists and analysis are now near-instant (above), so
the probe's time is the header reads themselves, still bounded by its 5 s per candidate and 10 s
budget. The link step also saves one TorBox call (the torrent fetched to check that it is ready
is reused to find the file id).

## Timing log

One INFO line per stream start (success, failure or cancellation), with durations in
milliseconds and nothing else (no titles, hashes, links or tokens):

```
INF debridstream: Stream start timings mediaId=21 episode=8 outcome=ok searchMs=11020 cacheCheckMs=640 fileListMs=0 analyzeMs=180 probeMs=3900 addMs=450 linkMs=1300 totalMs=17600
```

| Field | Step |
|---|---|
| `searchMs` | provider search |
| `cacheCheckMs` | filtering and ranking, including the batched cache check |
| `fileListMs` | file list lookups of the candidates tried before the probe (manual selection: its whole analysis) |
| `analyzeMs` | finding the episode file in those lists |
| `probeMs` | subtitle-aware step (0 when off or not applicable) |
| `addMs`, `linkMs` | adding the torrent, waiting for the link |
| `totalMs` | from the start request to the link (or the failure) |
| `outcome` | `ok`, `failed` or `cancelled` |

A `fileListMs` in seconds means the `torrentinfo` fallback ran (the torrent isn't cached on
TorBox); an `analyzeMs` in seconds would point at the analyzer again.

### Provider links stay out of the logs (#79)

A release's provider link (for a streaming addon, its playback URL, which can carry the user's
private addon configuration) is never logged. When a release picked by hand is analyzed, when
its magnet can't be fetched and when it can't be added, the logs (debrid, torrent streaming and
auto-select) and the error shown to the user name the release instead, e.g.
`debridstream: Analyzing torrent "Show S01E09 1080p" for Show`.

### The debrid service's key stays out of errors (#272)

Go's HTTP client and `url.Parse` put the whole URL in their errors, and a debrid service's URLs
can carry the user's API key (TorBox's `requestdl?token=…`, its download links, AllDebrid's
`apikey=…`). Every provider (TorBox, Real-Debrid, AllDebrid, Premiumize) passes its request
errors through `logging.RedactError` (`internal/shared/logging`): each URL in the text keeps
only its scheme and host (`Get "https://api.torbox.app/…": EOF`), token-like parameters and
bearer tokens become `<hidden>`. Only the text changes (#278): `errors.Is` and `errors.As` still
see the whole chain (`context.Canceled`, a sentinel wrapped next to the HTTP error), and a
`*url.Error` that `errors.As` finds is a copy whose URL keeps only its scheme and host. The stream start redacts again before its "Failed to …" statuses, the answer of
an awaited start (the HTTP 500 body, a plugin's rejected promise), its step reasons and its
logs; so do the debrid routes and the plugin debrid API.

Since #278 the same rule covers the rest of the way to the player and the local download:

- The direct stream logs the download link (TorBox's carries the token) only as its scheme and
  host, the HTTP read seeker and the content type check redact their errors, and an error from
  a stream that fails to load is redacted before it is shown on the player (the TV).
- `RedactText` also hides URL-encoded parameters (`token%3D…`), JSON members (`"token":"…"`),
  `X-Api-Key:` and `api_key:` values, `Authorization: Basic …` and `Token …` credentials and
  JSON-escaped URLs (`https:\/\/…`), and leaves plain text alone ("the bearer of bad news",
  `sort key=title`, the bracket after a URL).
- A magnet link is logged as its info hash only (`logging.RedactMagnet`): the trackers of a
  private tracker's release carry the user's passkey. A search plugin's error (its tracker's
  download URL) is redacted before it is logged.
- The local download names its file with the last part of the decoded name the service sends
  (Content-Disposition or the link's path), so a name with `../` or `..%2F` stays inside the
  download folder; a name with nothing usable left, or one Windows can't use (a device name
  such as `CON`, a `:`, a control character), keeps the default name, and a name over 200
  bytes is cut, keeping its extension.
- `RedactText` keeps only the first 8 KB of a text (the cut is marked), so a whole answer body
  costs little to redact.

### The debrid API key never leaves the server (#277)

The key is read only by the server (the provider's `Authenticate`). The debrid settings write
their JSON without it (`models.DebridSettings.MarshalJSON`), with `apiKeyConfigured` instead, so
`/status`, `GET`/`PATCH /api/v1/debrid/settings`, websocket events and logs never hold it;
plugins get `ForClient()` (`$app.debrid.getSettings()`) or that JSON (`$app.appSettings`). A
save from a client or a plugin goes through `KeepStoredApiKey`: an empty or missing `apiKey`
keeps the stored key, a new one replaces it, `clearApiKey: true` removes it. The web's debrid
settings show whether a key is saved, never the key:

| Before | After | After, "Remove key" clicked |
|---|---|---|
| ![Debrid settings before: the API key field holds the saved key](../images/debrid-settings-api-key-before.webp) | ![Debrid settings after: "API key configured", an empty "Replace API key" field](../images/debrid-settings-api-key-after.webp) | ![Debrid settings after "Remove key": "Will be removed when you save"](../images/debrid-settings-api-key-after-remove.webp) |

### Clients don't learn which debrid service is used

The owner wants the TV and the web never to learn which debrid service the server uses. What a
stream start sends them never names it: the status texts are "Waiting for the release's
files…" and "Downloading the Spanish release… 37%" (they were "Waiting for TorBox to find the
release's files…" and "Waiting for TorBox to prepare the Spanish release… 37%"), and every error
text a client reads (the "Failed to …" statuses, the player's abort reason, an awaited start's
answer, the step reasons, the file list's error) goes through `domain.ClientText`
(`internal/modules/playback/domain/clienttext.go`): a service name as a whole word ("torbox:
Failed to add torrent") or a service's host (`api.torbox.app`, its CDN) becomes "debrid
service", and every link becomes "(link)" (its host names the service). A name inside a
release name or a path ("Show.TorBox.Edition", "/data/torbox-cache/") is left alone. The server's logs don't name the service either (since #100's test-server run: the
owner's logs get shared when asking for help, and the PR checklist greps `docker compose logs`
for the names): the adapters' log lines and errors start with `debrid:` whichever service it
is (Seanime prefixed them with `torbox:`, `realdebrid:`, `alldebrid:`, `premiumize:`), an
answer that couldn't be decoded is `debrid.ErrUnexpectedAnswer` (Go's JSON error names the type
it decodes into, `torbox.Torrent`), and the auto-select's and the language wait's log lines say
"the debrid service". Its links and hosts are hidden too: the adapters, the debrid routes, the
download and the direct stream reader log and return links through `logging.RedactServiceURL`,
`RedactServiceText` and `RedactServiceError`, which turn every link into `debrid://…` and every
host one of those links named (also in Go's network errors, `lookup api.example: no such host`)
into `debrid-host` (`RedactURL` keeps scheme and host, right for other links). Outside the stream start, the
debrid settings (where the service is chosen) and the debrid account page still name it, and
`/status` still tells the provider id (the TV's batch history relies on it).

## Search time

## Releases whose file list TorBox can't read yet (#74)

To pick the episode's file, the stream start needs the torrent's file list before adding it.
For a release TorBox has cached it is known at once ([below](#file-lists-from-torboxs-cache));
for one it hasn't, TorBox's `torrentinfo` must read the metadata from the BitTorrent network.
For a fresh release with few peers that often takes longer than its 10 s limit, or doesn't
finish at all: on 2026-12-02 a 14-seeder release failed with 8 s, 30 s and 60 s timeouts, and a
50-seeder one needed the full 30 s. Before #74 such a release couldn't be played ("Failed to
analyze torrent, torbox: torrent info timed out after 10s") and was never added.

Now, when TorBox can't read the list (`debrid.ErrFileListUnavailable`: the lookup failed or
timed out, or it answered without files), the release is **added first**. The TV shows
"Waiting for the release's files…", then the download's progress on each read
("Downloading… 37%", "Downloading the Spanish release… 37%" in a language wait), the server
reads the account's file list every 2 s (TorBox lists an added torrent's files as soon as it has the metadata), then picks
the file as for a manual pick (single file, the file chosen by hand, or the analyzer) and
continues with the usual download wait.

- **No useless lookup for a release known to be uncached** (plan §4.6 bis): a manual pick first
  asks the service whether it has the release cached. When it says no, the start no longer asks
  it for the file list anyway (TorBox's `torrentinfo` swarm lookup: about 10 s, and it almost
  never finishes for a fresh release): it adds the release straight away and chooses the file
  from the account's list, with the same choice (the only file, or the analyzer). In the real
  #75 test this saves the ~10 s the answer took before the add. **Not when the user picked a
  file:** its index is a position in the file list they were shown (the previews, read by this
  lookup, which TorBox's adapter remembers, so it costs nothing then), and the account's list
  can come in another order and leaves out nameless entries. A service
  without `debrid.AddedTorrentFileLister` still does the lookup (it has no other way to choose
  the file), and so does auto-select's waited-for language release (`resolveWaiting`): its file
  is chosen with auto-select's own fallbacks (the single video file, the season/episode mapping,
  the absolute marker) and its "same work?" check, which need the list; only when the lookup
  fails does it go to the account's list.
- **Stall cutoff, not a fixed limit** (plan §4.6 bis): the wait for the file list gives up when
  the download **stops making progress for 45 s** (`StartPolicy.FilesStall`): the start goes
  through `stalled`, then `failed`, and the client reads "The download stopped: no progress for
  45s (at 12%). Try another release.". A slow download that keeps moving isn't cut; a ceiling of
  2 hours (`StartPolicy.FilesLimit`, it was a fixed 10 minutes before) is only a safety net
  ("the release's files were not found within 2h0m0s (no one sharing it?)"). The release stays
  in the account either way. On the TV the ceiling rarely matters: a viewer session ends after
  15 minutes without requests from its device (`sessions.DefaultIdleTimeout`), which cancels
  its start, so the 2 hours apply mostly to the web and to plugins.
  - **What counts as progress:** what the service reports on each read of the account
    (`debrid.AddedTorrentStatusReader`): a download speed above zero (bytes are coming even when
    the fraction is refreshed or rounded slowly: a big pack can take more than 45 s per
    percent), or a change of the downloaded fraction or bytes, of the number of seeders or peers,
    or of the service's own state (`metaDL` → `downloading`: the metadata was found). The first
    report counts. Peers that stay connected without sending anything don't: a real TorBox
    torrent sat `incomplete` at 0.6 % with 2 peers and speed 0. TorBox reports
    `download_state`, `progress` (about seven significant digits; the bytes are progress ×
    size), `download_speed`, `seeds` and `peers` even while its file list is still `null`. A
    service that reports nothing about the download (only the file list) can't be judged
    stalled: only the ceiling applies to it.
  - **Weak signs alone keep it going for 10 minutes at most** (`StartPolicy.FilesNoDataLimit`):
    a moment of speed or peers and seeders coming and going reset the 45 s window, but when no
    byte, fraction or state has moved for 10 minutes the wait gives up anyway ("The download
    stopped: nothing downloaded for 10m0s (at 12%). Try another release."), so a dead torrent
    whose peer count oscillates doesn't wait for the ceiling.
  - **Slow phases get 5 minutes instead of 45 s** (`StartPolicy.FilesSlowPhaseStall`): fetching
    the torrent's metadata (a state with "meta", TorBox's `metaDL`, often with no seeder yet)
    and processing the finished download (100 % or a "processing" state while the file list is
    still empty). Nothing visibly moves then although the release is fine; a torrent whose
    metadata never comes is still cut after 5 minutes, not at the ceiling.
- **"Wait for the release with my language":** when the waited-for release's list can't be
  read, auto-select still waits for it instead of dropping it, and the stream start uses the
  same steps within `SEANIME_AUTOSELECT_LANGUAGE_WAIT`. The language wait's own "45 s without
  progress" isn't counted while the files are awaited (that wait reads only the link step's
  progress), but the file-list stall cutoff above is: a stalled download falls back to the
  other release as soon as it stalls; the time limit still applies too.
- A missing API key or a rate limit (429) is still an error. Other services keep Seanime's
  behaviour (only TorBox implements `debrid.AddedTorrentFileLister`).
- Normal auto-select (no language wait) still skips a candidate whose list can't be read and
  tries the next one.

Code: `internal/modules/debrid/contracts/pending_files.go`, `internal/modules/playback/application/debridstream/pending_files.go`,
`internal/modules/debrid/infrastructure/torbox/file_list.go` (`AddedTorrentFiles`, `swarmUnavailable`).

The search step is dominated by the slowest search provider. With AIOStreams, that is usually a
live-scraping source and its own timeout (for example Comet's `LIVE_SCRAPE_TIMEOUT`); that is
configured where AIOStreams runs, not in this server.

## Code and tests

`internal/modules/debrid/infrastructure/torbox/file_list.go` (cache, fallback, file matching),
`internal/modules/releases/application/analyzer/analyzer.go` (no relation tree with a forced media),
`internal/modules/releases/application/autoselect/timings.go` and `internal/modules/playback/application/debridstream/start_timings.go` (the
log line).

```sh
go test ./internal/modules/debrid/infrastructure/torbox/ ./internal/modules/releases/application/analyzer/ ./internal/modules/releases/application/autoselect/ ./internal/modules/playback/application/debridstream/
```

- `torbox/file_list_test.go` (fake TorBox API): a cached torrent's files come from one batched
  check with no `torrentinfo` call; a miss falls back to `torrentinfo` with the short timeout, and
  a hanging swarm lookup gives up after 10 s; a file is mapped to TorBox's id by path when
  `mylist` orders files differently and names repeat; the cache's TTLs and copies.
- `analyzer/force_match_test.go`: with a forced media, at most one AniList request for a
  12-entry franchise (it made 12 and took 20 s before).
- `autoselect/debrid_fast_start_test.go`: the #37 rules and the #39 season guard on TorBox-style
  file lists through the real analyzer, same-name files in season folders, step timings.
- `client/start_timings_test.go`: the log line's fields, written once, no secrets.
- `client/pending_files_test.go`, `torbox/pending_files_test.go` (#74): an uncached release
  whose file list TorBox can't read is added, its file is chosen from the account's list (also
  the one picked by hand in a pack) and streamed; the ceiling; a service without the
  account file list keeps the error; with "wait for my language", metadata fetching isn't a
  stall and the time limit still falls back. `debridstream/pending_files_stall_test.go`: a
  download stuck at 12% gives up at the stall (`stalled`, then `failed`, the plain message), a
  slow one that keeps moving isn't cut, a stalled waited-for language release falls back;
  `domain/startpolicy_test.go`: what counts as progress and when the wait gives up (an hour of
  downloading in microseconds). `autoselect/language_hints_test.go`: the
  waited-for release stays picked when its list can't be read.
- `client/provider_link_logs_test.go`, `torrentstream/provider_link_logs_test.go`,
  `autoselect/provider_link_logs_test.go` (#79): with a provider link holding a fake secret, a
  manual pick (started, and failing to get its magnet) and auto-select's magnet and add errors
  log the release's name and never the secret, in the logs or in the error shown to the user.
