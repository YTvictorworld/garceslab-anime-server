# Modifications

Garceslab Anime is a modified version of [Seanime](https://github.com/5rahim/seanime)
(GPL-3.0), derived from tag **v3.10.5** (commit `d4d58b22`). This file is the prominent
notice of modifications required by section 5a of the GPL-3.0. Every change is also in the
git history.

Maintained independently since 2026-11 by YTvictorworld.

## 2026-11 (base, phase 0)

- **Direct stream without a `Range` header** (`internal/directstream/httpstream.go`, with a
  test in `httpstream_test.go`): a request for a debrid/HTTP stream that doesn't send a
  `Range` header (as LG webOS's native player does) used to get the headers but no body.
  It is now proxied as a full-file request, and an empty `Range` header is no longer sent to
  the CDN.
- **Updater disabled** (`internal/updater`, `internal/handlers/releases.go`): Garceslab Anime never
  checks for or installs Seanime releases, which would replace it. "Check for updates"
  always answers that there is none, and self-update returns an error.
- **Branding:** a placeholder Garceslab Anime logo (`branding/logo.svg`, exported by
  `branding/export.sh`) replaces Seanime's logo, favicons, PWA icons, the embedded server logo
  and the Windows icon; the web UI's window/page titles and PWA manifest say "Garceslab Anime";
  the settings page's donate link points to this project's source code; the getting-started
  page credits Seanime by 5rahim.
- **Links:** the changelog and API docs the server downloads, the Discord Rich Presence button
  and the updater's GitHub fallback point to this repository instead of Seanime's.
- **Project files:** this file, `NOTICE`, a new `README.md` and `CONTRIBUTING.md`, issue and
  pull request templates (Seanime's `FUNDING.yml` and issue templates removed), a
  `Dockerfile` and `.dockerignore` (rootless image), GitHub Actions CI and Dependabot
  (`.github/`). Seanime's own release and Electron workflows were removed from
  `.github/workflows` because they publish Seanime-named builds; they remain in Seanime's
  repository.

Nothing else differs from Seanime v3.10.5 yet. Planned changes (local profiles without an
AniList account, several playbacks at the same time) will be listed here as they land.

## 2026-11 (search suggestions)

- **Prefix search suggestions** (`internal/titleindex`, `internal/core/title_index.go`,
  `internal/handlers/search_suggest.go`, route in `internal/handlers/routes.go`, public route in
  `internal/profiles/public_routes.go`): `GET /api/v1/search/suggest?q=&limit=` suggests anime
  from the first letters of a title or synonym ("ble" -> Bleach), which AniList's search can't
  do. The index is built from manami-project's anime-offline-database (ODbL), downloaded at
  runtime into the data directory and refreshed weekly; only entries with an AniList id are kept.
  Without the database the endpoint returns an empty list. The web search page's typeahead uses
  it first and falls back to AniList. `SEANIME_TITLE_INDEX_DISABLED=true` turns it off.
  Codegen gives the `titleindex` package the `TitleIndex_` prefix.

## 2026-11 (episode tags)

- **Canon / filler / recap episode tags** (`internal/episodetags`, `internal/core/episode_tags.go`,
  `internal/handlers/anime_episode_tags.go`, route in `internal/handlers/routes.go`, public route
  in `internal/profiles/public_routes.go`): `GET /api/v1/anime/episode-tags/{id}` returns
  `{status: "ready"|"pending"|"unavailable", malId, episodes: {"<n>": "canon"|"filler"|"recap"|"mixed"},
  hasNonCanon, fetchedAt, source}` for an AniList anime, from MyAnimeList data (looked up by the
  media's `idMal`) served by the Jikan-compatible APIs Tenrai, jikan-edge and Jikan. It never
  waits for the network: a cache miss queues a background fetch (all pages) and answers
  "pending". Requests go out one at a time, at least 1 s apart per API (1.5 s for jikan-edge and
  Jikan), and rotate to the next API on 429 (honouring Retry-After), 5xx or a connection failure;
  a failing API rests on an exponential cooldown (30 s doubling, capped at 30 min). The cache is
  global (one JSON file per MAL anime in `<data dir>/episode-tags`, not in the profiles
  database): daily refresh while airing, 30 days once finished. MAL episode numbers map 1:1 to
  the episode list's `episodeNumber`; anime that MAL and AniList split differently (split cours,
  absolute numbering) get shifted or missing tags. `SEANIME_EPISODE_TAGS_PROVIDERS` and
  `SEANIME_EPISODE_TAGS_DISABLED` configure it. Codegen gives the `episodetags` package the
  `EpisodeTags_` prefix. The web anime page shows a CANON / FILLER / RECAP / MIX pill on episode
  cards when the anime has at least one filler or recap episode.

## 2026-11 (profiles, phase 3: AniList-like features)

- **Favourites, full entry editor, custom list management, recently watched**
  (`internal/profiles/localplatform/{favourites,editor,customlists}.go`,
  `internal/handlers/profiles_library.go`), stored per profile on the existing tables. The web
  adds a favourite button, notes/private/custom lists in the entry editor and "Manage lists";
  stats are computed locally. See `docs/profiles-phase3.md`.
- **Private AniList import with a one-time token** and favourites import
  (`internal/profiles/importer/anilist_account.go`); the token is never stored.

## 2026-11 (profiles, phase 4: polish)

- **Player preferences per profile** (`internal/profiles/settings/player.go`,
  `internal/handlers/profiles_player.go`): `GET/PATCH /api/v1/profiles/me/player-prefs` keep
  each profile's player preferences in `profile_settings.value.player`, with a typed, range
  checked `tv` section and a `web` section (video core and media core objects). Device-only
  settings are refused. The web player (`profile-player-prefs-sync.tsx`) loads and saves them
  per profile.
- **More avatars** (`internal/profiles/avatars`): 30 more, in the CC0 styles Open Peeps,
  Pixel Art, Voxel Bot, Clay, Sprouts and Planets and the CC BY 4.0 style Adventurer (with its
  attribution in `catalog.json`, `LICENSES.md`, the README and the avatar pickers). The
  runtime check and `.github/scripts/check-avatars.go` only accept CC0 1.0 and CC BY 4.0, and
  CC BY entries need a credit.
- **`profile_audit`** (`internal/profiles/store/migrations.go` step 2, `service.go`,
  `internal/handlers/profiles_audit.go`): a `detail` column, renames ("Old → New"), changed
  fields, imports (with the source) and exports are recorded; the web's
  Settings → Profiles → Recent changes shows them.
- **Announcements off** (`internal/constants`, `internal/updater/announcement.go`, web
  `main-layout.tsx`): the upstream announcement feed is no longer fetched or shown.
- **Fan art removed:** `seanime-web/public/luffy-01.png` is replaced by the Garceslab Anime
  logo in the error and "no results" illustrations.
- **Branding:** user-facing web texts say "Garceslab Anime" instead of "Seanime" (credits,
  identifiers, storage keys and references to upstream services unchanged).
- **Docs:** `docs/self-hosting-webos.md` (Docker Compose, TV app, first run, profiles, PINs,
  optional AniList).

## 2026-11 (profiles, phase 2: up to three people watching at once)

- **Per-client debrid streams** (`internal/debrid/client/stream.go`, `repository.go`):
  direct streams (the client plays the debrid link itself: `externalPlayerLink`, `none`,
  `noneAndAwait`) get one slot per client id, with their status events sent to that client
  only; relayed streams keep upstream's single slot. A relayed start never cancels another
  client's direct stream and vice versa. The link sent to an external player is no longer
  logged. The torrent auto-select status of a direct stream goes to its client only
  (`internal/torrents/autoselect`), and its auto-select profile is the requesting profile's
  (`db_bridge.FindAutoSelectProfileCtx`).
- **Viewer sessions** (`internal/profiles/sessions`, `internal/handlers/profiles_viewers.go`,
  `internal/core/profiles.go`): at most `SEANIME_MAX_VIEWERS` (default 3) devices watch at
  once; a fourth gets `409 LANES_FULL` naming who is watching. Sessions end on stop, after
  the websocket stays closed for `SEANIME_VIEWER_DISCONNECT_GRACE` (45 s), after
  `SEANIME_VIEWER_IDLE_TIMEOUT` (15 min), from Settings → Profiles → Now watching
  (`GET /api/v1/profiles/viewers`, `POST /api/v1/profiles/viewers/:sessionId/stop`), or when
  the profile is deleted. Manual progress tracking is per session. The phase 1 playback lane
  stays for relayed playback and takes one of the slots.
- **Web:** the LANES_FULL message names who is watching; Settings → Profiles shows "Now
  watching" with Stop.
- **Tests and docs:** `internal/profiles/sessions/sessions_test.go`,
  `internal/debrid/client/stream_sessions_test.go`, `internal/handlers/profiles_viewers_test.go`,
  an end-to-end check against a throwaway server (`scripts/e2e-phase2.sh`,
  `internal/e2e/phase2`), and `docs/phase2-direct-play.md`.

## 2026-11 (subtitle-aware debrid auto-select)

- **Auto-select reads subtitle languages** (`internal/torrents/trackprobe` (new),
  `internal/torrents/autoselect/track_select.go` (new), `autoselect.go`): release names rarely
  say which subtitle languages a file has, so after the name-based choice a debrid auto-select
  reads the MKV header (EBML header, SeekHead, Tracks; attachments and clusters are skipped)
  of up to `SEANIME_AUTOSELECT_PROBE_TOP` (default 4, `0` = off) cached candidates over HTTP
  Range: at most 2 MiB and 5 s per file, 10 s in all, link requests at least 500 ms apart,
  stopped by a 429. It then prefers, among candidates with the same resolution, the
  highest-ranked one that has a full (not forced, not "Signs & Songs") subtitle track in the
  profile's preferred language (or a preferred dub language), else keeps the name-based
  choice. Results are cached per (provider, info hash, file path) in
  `<data dir>/track-probe` for 180 days. Language codes, IETF tags and names are normalised
  (`spa`, `es-419`, "Español", "Latino", "Castellano" are all Spanish). The preference comes from
  the requesting profile's TV player settings, else from its auto-select profile's languages;
  without one nothing is probed. Progress ("Checking subtitle languages… (2/4)") goes to the
  requesting client only (auto-select status, direct-stream open step, debrid stream state);
  the decision is logged at INFO without links. Torrent streams are not probed (that would
  need data from peers).
- **TorBox** (`internal/debrid/torbox/cached_link.go` (new), `torbox.go`): `CachedFileLink`
  (`debrid.CachedFileLinker`) returns a link to one file of a cached torrent, adding it with
  `add_only_if_cached` (never a download) and removing it afterwards unless it is the pick;
  429 answers are reported as `debrid.ErrRateLimited`; the download link is no longer logged.
- **Matroska** (`internal/matroska`): `FlagForced` is parsed (was always false).
- **Tests:** `internal/torrents/trackprobe/probe_test.go` (fixtures in `testdata/`,
  regenerated by `testdata/make-fixtures.sh`), `internal/torrents/autoselect/track_select_test.go`,
  `internal/debrid/torbox/cached_link_test.go`, `internal/debrid/client/track_probe_test.go`.

## 2026-11 (documentation and contribution rules)

- **Docs:** a feature overview with screenshots in `README.md`; `docs/` is the home of all
  documentation (`docs/README.md` index, new `profiles.md`, `configuration.md`,
  `subtitle-autoselect.md`, `title-search.md`, `episode-tags.md`; `self-hosting-webos.md` and
  `phase2-direct-play.md` updated); screenshots in `docs/images/` (WebP, made-up profiles).
- **Contribution rules:** `CONTRIBUTING.md` (issue first, tests with regression tests and docs
  in every PR, the "(WIP)" rule), a new `AGENTS.md`, the pull request checklist and issue
  templates (`.github/`), `scripts/check.sh` (the Go checks CI runs) and the
  `PR ready (WIP rule)` workflow (`.github/workflows/pr-ready.yml`,
  `.github/scripts/pr-ready.sh` with its tests). The existing CI workflows are unchanged.

## 2026-11 (Go dependency updates, chromedp v0.24)

- **Go dependencies:** the 28 minor/patch updates of Dependabot's `go-minor-patch` group
  (`go.mod`, `go.sum`), including `github.com/chromedp/chromedp` v0.16.0 -> v0.24.0 and
  `github.com/chromedp/cdproto` v0.160.8, whose Go API changed.
- **Extension `ChromeDP` bindings** (`internal/goja/goja_bindings/chromedp.go`): moved to
  chromedp v0.24's API (generic actions that return their value, `Do`, `Listen`, raw CDP calls
  through the action's target, events marshalled with cdproto's JSON options). The JS API that
  extensions use is unchanged. Tests: `chromedp_surface_test.go` (no browser),
  `chromedp_values_test.go` (real browser); the existing browser tests can run with
  `GARCESLAB_CHROMEDP_TESTS=1`, and three of them that had bugs in the test code (and an
  unconditional skip of the screenshot test) were fixed. See `docs/dependencies.md`.

## 2026-11 (playback manager without a media player)

- **No panic without a desktop media player** (`internal/library/playbackmanager/playback_manager.go`,
  `progress_tracking.go`, tests in `playback_manager_test.go` and `internal/playlist/manager_test.go`):
  `SetMediaPlayerRepository` stored the repository from a goroutine, and the playback manager
  dereferenced it without a nil check, so a playlist episode change (which always calls `Cancel`)
  right after start-up, or on a server whose settings have no media player section, panicked. The
  repository is now stored before the call returns, guarded by its own lock, and every use returns
  `ErrNoMediaPlayer` instead of panicking. See [docs/testing.md](docs/testing.md).
- **Playlist manager state behind a lock** (`internal/playlist/manager.go`): the current playlist,
  episode, client id and cancel function are read and written through locked getters/setters, the
  playlist goroutine keeps its own context, and `markCurrentAsCompleted` no longer unlocks a mutex it
  doesn't own. Fixes data races found with `go test -race`. The test `FakePlatform`
  (`internal/testmocks`) records update calls under a mutex.

## 2026-11 (versioning and releases)

- **Own version** (`internal/constants/constants.go`, `internal/handlers/status.go`,
  `internal/core/app.go`): Garceslab Anime has its own version, `GarceslabVersion` (starting
  at 1.0.0), returned as `garceslabVersion` in the status response and logged at startup.
  Seanime's `Version` (3.10.5) is unchanged, because extensions, Nakama, config migrations
  and the TV app compare it.
- **Release workflow** (`.github/workflows/release.yml`, `.github/scripts/release-check.sh`
  with its tests): it can be run from `main` with a version (it then creates the tag), and it
  fails with a message instead of skipping when it is run without `confirm = publish`, from
  another branch or with a version that doesn't match. See `docs/releasing.md`.

## GPL-3.0 compliance checklist

- [x] **Prominent modification notices with dates (§5a):** this file, `NOTICE`, the README's
      "Credits & License", and the git history (every change is a dated commit).
- [x] **License files untouched:** `LICENSE` is Seanime's GPL-3.0 text, unchanged. Copyright
      and license notices in the sources are kept.
- [x] **Same license, no additional restrictions:** modifications are GPL-3.0; nothing in this
      repository adds terms to it.
- [ ] **Source for every binary we distribute (§6):** every published image must be built
      from a git tag in this repository. The image carries
      `org.opencontainers.image.source` and `org.opencontainers.image.revision` labels
      (see `Dockerfile` and `.github/workflows/release.yml`), and the release notes link to
      the tag. Ticked when the first release is published.

## 2026-11 (TV app updates)

- **Proxy to an optional TV app updater** (new `internal/tvupdates`, `internal/core/tv_updates.go`,
  `internal/handlers/tv_updates.go`; `TVUpdates` field and its initialisation in
  `internal/core/app.go`, routes in `internal/handlers/routes.go`): `GET /api/v1/tv-updates/status`,
  `POST /api/v1/tv-updates/install` and `/later`, and `GET`/`PATCH /api/v1/tv-updates/settings`
  forward to a self-hosted updater with a shared token that never leaves the server
  (`SEANIME_TV_UPDATER_URL`, `SEANIME_TV_UPDATER_TOKEN`, `SEANIME_TV_UPDATER_TOKEN_FILE`, or the
  web settings). The install is refused while a TV viewer session or a relayed playback runs.
- **Web:** a "TV updates" tab in Settings (`seanime-web/src/app/(main)/settings/page.tsx`, new
  `_containers/tv-updates-settings.tsx`, `src/api/hooks/tv_updates.hooks.ts`,
  `src/lib/tv-updates/`); generated API types updated (`codegen/`, with the `tvupdates` package
  prefix in `codegen/internal/generate_structs.go`). See `docs/tv-updates.md`.

## 2026-11 (plugin list writes during direct play, #26)

- **Plugins act for the profile of the playback** (`internal/plugin/profiles.go`,
  `internal/plugin/anilist.go`, `internal/plugin/anime.go`, `internal/core/profiles.go`,
  `internal/core/modules.go`, new `internal/core/profiles_attribution.go` and
  `internal/profiles/attribution.go`): Seanime's plugin `$anilist` list writes
  (`updateEntry`, `updateEntryProgress`, `updateEntryRepeat`, `deleteEntry`,
  `addMediaToCollection`) and `ctx.anime.getAnimeEntry` now act for the one profile that plays
  that anime (a direct-play viewer session or the relayed lane); collection reads and the
  plugins' collection refresh for the one profile that plays anything. Before, they only used
  the relayed lane owner, so a plugin's writes during direct play on the TV were all refused
  with `PROFILE_REQUIRED`, and during a relayed playback of another profile they went to that
  profile. Without exactly one owner (no playback, a guest, two profiles) writes are still
  refused, with a log line naming the extension and the reason. See
  `docs/profiles-extensions.md`.

## 2026-11 (web player: Spanish-first subtitle default)

- **Default subtitle languages** of the web player (`seanime-web/src/app/(main)/_features/video-core/video-core.atoms.ts`,
  new `video-core-subtitle-default.ts`): `es-419,spa,es,spanish,eng,en,english` instead of
  Seanime's `en,eng,english`. Settings whose saved value is exactly the old default are moved to
  the new one once (marker `subtitleDefaultVersion`), when read (`vc_settings`) and, for profiles,
  when the profile's saved settings are loaded (`_features/profiles/profile-player-prefs-sync.tsx`,
  written back through the sync). Tests in `video-core-subtitle-default.test.ts`; see
  `docs/profiles.md`.

## 2026-11 (track probe: subtitle codecs, #32)

- **Track codecs** (`internal/torrents/trackprobe/probe.go`, new `codec.go`): each probed track
  records its Matroska track number and `CodecID`, and subtitle tracks a kind (`text` for
  ASS/SSA/SRT/WebVTT/TextST, `image` for PGS/VobSub/DVB, else `unknown`), to measure how many
  releases have only image subtitles (which would need OCR before machine translation).
  Auto-select's choice is unchanged.
- **Cache v2** (`cache.go`): entries carry `"version": 2`. Entries without a version (v1) are
  still hits, with `Tracks.CodecsUnknown` set, so nothing is probed again; new probes write v2.
- **Log line** (`internal/torrents/autoselect/track_select.go`): one INFO line per probe,
  `trackprobe > Subtitle tracks file=… tracks="en:ass, fr:pgs" audio=…` (file name only, no link).
- **Report** (`main.go`, new `trackprobe/stats.go`): `seanime trackprobe-stats [--json]` prints a
  read-only summary of the cache directory instead of starting the server. See
  `docs/subtitle-autoselect.md`. Tests in `trackprobe/codec_test.go` (synthetic MKV headers)
  and `autoselect/track_select_test.go`.

## 2026-11 (debrid auto-select: single-file and season-named releases, #36)

- **Episode file in a debrid torrent** (`internal/torrents/autoselect/file_selection.go`, new
  `debrid_file_fallback.go`): when the torrent analyzer finds no file for the AniDB episode,
  `selectFileFromDebrid` now tries, in order, the torrent's only video file (as Seanime's P2P
  path already does), the file named with the season/episode the episode metadata gives the
  episode (AniDB 98 → S05E07 for Bleach), and an explicit absolute marker in the name
  (`Episode.98`, `- 098 -`, `(98)`). Each rule picks a file only when exactly one qualifies and
  its name doesn't contradict the episode; one INFO line names the file, episode and rule.
  The debrid file index and path are taken as before.
- **Analyzer** (`internal/torrents/analyzer/analyzer.go`): `newVideoFiles` is exported as
  `NewVideoFiles` (behaviour unchanged) for the auto-select tests. See
  `docs/subtitle-autoselect.md`; tests in `autoselect/debrid_file_fallback_test.go`.

## 2026-11 (auto-select: files of another season for absolutely-numbered episodes, #38)

- **Season guard** (`internal/torrents/autoselect/file_selection.go`,
  `debrid_file_fallback.go`, new `season_guard.go`): the analyzer's file hydrator gives a
  season-named file its in-season number as the AniDB episode, so for an absolutely-numbered
  entry `S05E07` (episode 98) could be selected as episode 7. In the debrid and P2P paths
  (including Seanime's P2P single-file shortcut), a file with an explicit season above 1 whose
  season/episode the episode metadata assigns to another main episode of the entry is now
  skipped, when the entry's episodes span several metadata seasons and the requested episode's
  mapping is complete and unique. One INFO line names the file, episode, expected and found
  season/episode. Per-season entries, files without a season, season-1 files and media without
  metadata behave as before. The analyzer itself is unchanged. See
  `docs/subtitle-autoselect.md`; tests in `autoselect/season_guard_test.go`.

## 2026-11 (faster debrid stream start, #43)

- **TorBox file lists from the cache** (`internal/debrid/torbox/torbox.go`, new
  `file_list.go`): the instant-availability check's `checkcached?format=list&list_files=true`
  answer is kept per info hash (30 min; "not cached" 2 min) and `GetTorrentInfo` answers from
  it, or from one `checkcached` call; `torrentinfo` (swarm lookup) is only a fallback, with
  `timeout=8`, `use_cache_lookup=true` and a 10 s limit (was 15 s / 30 s). The instant
  availability result is keyed by the hash as the caller gave it (case-insensitive match).
- **TorBox file IDs** (`torbox.go`, `cached_link.go`): a file's ID is its path in the torrent
  (was its base name), and it is mapped to TorBox's file id by path, then name and size, never
  by position. Base names from older callers still work. The link step reuses the torrent it
  just fetched instead of fetching it again.
- **Torrent analyzer** (`internal/torrents/analyzer/analyzer.go`): with `ForceMatch` it no
  longer fetches the AniList prequel/sequel tree nor runs the matcher, whose result was
  overwritten by the forced media (one rate-limited request per related entry, tens of seconds
  for a long franchise). Without `ForceMatch` nothing changes.
- **Timing log** (`internal/debrid/client/stream.go`, `finder.go`, new `start_timings.go`;
  `internal/torrents/autoselect/autoselect.go`, `file_selection.go`, new `timings.go`): one INFO
  line per debrid stream start with each step's duration (search, cache check, file list,
  analyze, probe, add, link, total), no names or links. The auto-select status shows the
  selected file's base name. See `docs/debrid-stream-start.md`; tests in
  `torbox/file_list_test.go`, `analyzer/force_match_test.go`,
  `autoselect/debrid_fast_start_test.go`, `client/start_timings_test.go`.

## 2026-11 (auto-select: the subtitle-language decision follows the probed tracks, #44)

- **Ranked languages** (`internal/torrents/autoselect/track_select.go`): a candidate's score now
  depends on the position of the matched language in the preference list. Before, any
  preferred language scored the same, so with `es-419, spa, es, spanish, eng, en, english` an
  English-only release counted as "has the preferred subtitles", probing stopped at it and the
  log printed the first preference ("has spa subs"). Now Spanish beats English, only the first
  preferred language stops the search (the other candidates are checked within the existing
  limits), and the log names the language actually found (`Kept … (has eng subs)`,
  `No checked candidate has spa subs (3 checked), keeping … (eng only)`).
- **Text subtitles only** (`track_select.go`, `trackprobe/codec.go` `DirectPlayText`): a subtitle
  track counts only if the TV can show it in direct play (ASS/SSA, SRT, WebVTT); image tracks
  (PGS, VobSub, DVB) no longer count. Tracks of v1 cache entries (no codec) count as before.
  The release description in the log marks languages that don't count (`spa(pgs)`,
  `spa(forced)`, `spa(signs)`). See `docs/subtitle-autoselect.md`; tests in
  `autoselect/track_decision_test.go` and `trackprobe/codec_test.go`.

## 2026-12 (auto-select: subtitle languages in release names and releases that aren't cached yet, #54)

- **Language hints in release names** (new `internal/torrents/autoselect/language_hints.go`;
  `comparison.go`, `autoselect.go`): names such as `(sub. español)`, `[Spanish]`, `VOSE`,
  `es-419` give a subtitle-language hint (multi-subtitle names give none). In a debrid
  auto-select with a language preference, a hinted release moves up the ranking past releases
  without one, never past a better resolution; the cached-first threshold now uses the highest
  score instead of the first candidate's. `trackprobe.LanguageName` names a language for logs.
- **Probing** (`track_select.go`): hinted cached candidates are probed first; each candidate has
  its own 3.5 s limit (was 5 s, which one slow host could stretch to the whole 10 s budget);
  while nothing has the first preferred language, up to 2 more candidates within 15 s in all;
  a candidate that couldn't be probed, and an uncached one, count by their name's hint; real
  tracks override a hint; one summary line per decision.
- **Uncached releases with the preferred language** (`track_select.go`, `autoselect.go`
  `Result.Fallback`/`WaitLanguage`; `internal/library/anime/autoselect_types.go`
  `uncachedLanguage`; `internal/debrid/client/track_probe.go`, `finder.go`, `stream.go`, new
  `language_wait.go`; web `autoselect-profile-form.tsx`, generated `types.ts`): a per-profile
  setting chooses between starting the best cached release (default, with the reason logged)
  and waiting for the uncached one, with a time limit (`SEANIME_AUTOSELECT_LANGUAGE_WAIT`,
  default 3 min), a 45 s stall limit, a "Waiting for TorBox to prepare the Spanish release…"
  status and a fallback to the best cached release. Before, an uncached name-based choice
  waited without a limit and uncached releases were never chosen for their language. See
  `docs/subtitle-autoselect.md`; tests in `autoselect/language_hints_test.go` and
  `client/language_wait_test.go`.

## 2026-12 (data races: playback progress and video core, #66)

- **Playback progress** (`internal/library/playbackmanager/progress_tracking.go`): when an
  episode or stream finished, `handleVideoCompleted` and `handleStreamingVideoCompleted` notified
  the playback subscribers from a goroutine that read the playback state while
  `autoSyncCurrentProgress` set its `ProgressUpdated` flag (`go test -race` data race). Subscribers
  (playlists, plugins) could get either value. The goroutine now gets a copy of the state taken
  before the AniList sync, so the "status changed" event on completion always carries the state
  from before the sync; the client still learns of the update from the "progress updated" and
  "video completed" events. Covered by `TestPlaybackManagerUnitLocalPlaybackStatusAndProgressTracking`
  and `TestPlaybackManagerUnitStreamPlaybackStatusAndProgressTracking`.
- **Tests only:** `TestPlaybackManagerLiveRepositoryStreamCompletionSyncsProgress` read the history
  map while the repository goroutine was still writing it (the AniList call it waited for happens
  before that write); it now waits for the entry under the event lock. The video core tests'
  recording WebSocket manager keeps the sent events under a mutex, because `GetSkipData` and the
  player state requests send from a goroutine while the test polls them. `go test -race -count=20`
  passes for `videocore`, `playbackmanager`, `playlist` and `nativeplayer`.
## 2026-12 (data races: extension fetch binding, #64)

- **Fetch callbacks and the provider call share the runtime** (new
  `internal/util/goja/runtime_lock.go` `RuntimeLock`, `async.go` `WaitForPromiseLocked`;
  `internal/goja/goja_bindings/fetch.go` `BindFetch`; `internal/extension_repo/goja_base.go`
  `callClassMethod`): a `goja.Runtime` is not goroutine-safe, but `BindFetch` settled promises
  and ran their callbacks from its own goroutine while the provider call kept using the runtime
  and polled the promise from another. Both now hold a per-runtime lock; the call releases it
  only while waiting, and reads and exports the result under it. A panicking callback no longer
  stops `BindFetch`'s loop for good.
- **AbortSignal read on the runtime's goroutine** (`fetch.go` `Fetch`): the request goroutine
  read `signal.aborted` and called `signal._getContext()` itself. Both are now read when `fetch`
  is called; the request goroutine only checks the Go context.
- **Close during a request** (`fetch.go` `Close`/`respond`): closing the response channel while
  a request handed off its result was a data race and a "send on closed channel" panic; results
  that arrive after `Close` are dropped.
- Tests: `goja_bindings/fetch_test.go` (`TestFetchCloseWithRequestInFlight`, redirect tests
  under the runtime lock), `abort_context_test.go` (JS runs on the scheduler, as in plugin/ui),
  `common_test.go` (`TestGojaDocument` waits like the providers),
  `extension_repo/goja_anime_torrent_provider_test.go`
  (`TestGojaAnimeTorrentProviderCallClassMethodWithFetch`).
## 2026-12 (data races: plugins, #62)

- **UI register callback runs on the plugin scheduler** (`internal/plugin/ui/ui.go`
  `UI.Register`): `$ui.register(cb)` is called from the loader VM while the plugin loads, and the
  callback used to run on the UI VM from that goroutine. Anything it queued on the scheduler
  (`ctx.setTimeout`, `ctx.jobs.debounce`/`poll`, storage and state watchers, async settings
  actions) could start on the scheduler goroutine while the callback was still running, so two
  goroutines used the same goja runtime at once (`go test -race` caught it in
  `TestGojaPluginContextDXHelpers`; in the app it can corrupt the VM or crash a plugin that
  schedules short timers during register). The callback and the binding of `ctx` now run as a
  scheduler job, like every other UI VM access; its error is still returned by `Register` and
  is not reported a second time as an async exception. Test-only races in
  `internal/plugin/storage_test.go` and `app_settings_test.go` (the tests touched the runtime or
  read promise state off the scheduler) were fixed in the tests.
## 2026-12 (data race: AniList cache collection tracking, #60)

- **AniList cache layer** (`internal/platforms/shared_platform/cachelayer.go`): the "collection
  last fetched" time was a plain `time.Time` written by the tracking goroutines started after
  each collection fetch and by the cache invalidation of every list or progress update (a data
  race). It is now an `atomic.Int64` (Unix nanoseconds, 0 = never) read through
  `lastCollectionUpdateTime()`. Test: `cachelayer_race_test.go`.
## 2026-12 (data races: library scan and debrid download tests, #56, #47)

- **Library scan, files of the same anime** (`internal/library/scanner/hydrator.go`): the files
  of one anime are hydrated in parallel, and each one assigned the media and media ID shared by
  the whole group after the hydration hooks. That was a data race, and a hook's media for one
  file could leak into the other files of the same anime. Each file now works on its own copy.
  Test: `scanner/hydrator_parallel_test.go`.
- **Scan summary** (`internal/library/summary/scan_summary.go`): the matcher and the hydrator log
  to the scan summary from many goroutines; the log list is now guarded by a mutex, so no entry
  is lost (before, a test with 1000 concurrent logs kept about a third). Test:
  `summary/scan_summary_test.go`.
- **Debrid download tests** (`internal/debrid/client/download_test.go`, `repository_test.go`):
  the tests now wait until the download goroutine has finished before they restore the global
  hook manager and retry settings. Production code is unchanged: the global hook manager is set
  once at start-up, before any download can run.

## 2026-12 (data race: torrent search caches, #58)

- **Torrent search caches** (`internal/torrents/torrent/repository.go`): reloading the torrent
  providers (an extension added or removed, new settings) replaced the search cache map and
  filled it from a goroutine, while searches and the previous reload's goroutine still read it
  (a data race). The map is now cleared in place; a provider's cache is created on first use,
  as searches already did. Test: `TestReloadingProvidersWhileSearchingIsRaceFree`.

## 2026-12 (auto-select: subtitle checks that time out, #70)

- **Slow checks side by side** (`internal/torrents/autoselect/track_select.go`): checking a
  TorBox candidate that isn't in the account takes 3-5 s (several API calls before the header
  can be read), so with 3.5 s each, one after another, every candidate could time out and the
  10 s budget was spent without learning anything. Each candidate now has 8 s; when one has
  run for 1 s, the next starts next to it (at most 3 at once); fast ones still run one at a
  time. Link requests stay 500 ms apart across them; once a candidate has the first preferred
  language and those ranked above it are done, the others are cancelled. The 10 s / 15 s
  budgets are unchanged.
- **Source guess** (new `internal/torrents/autoselect/source_guess.go`): a checked candidate
  whose tracks couldn't be read counts by its name's hint, else by its source (CR, DSNP, NF
  WEB releases: Spanish, English, Portuguese, French, German likely), else a multi-subtitle
  name breaks ties among unknowns. Tracks beat a name hint, which beats a source guess.
- **Logs**: the summary and the decision line say why a candidate is unknown (step and time:
  `timed out after 8.0s getting a link from TorBox`, `cut off by the time budget …`), the
  summary counts `cutOff`, each probe line has its `ms`. See `docs/subtitle-autoselect.md`;
  tests in `autoselect/track_parallel_test.go`.

## 2026-12 (custom sources during an extension reload, #72)

- **Custom source list swapped at once** (`internal/customsource/customsource.go`): reloading the
  custom sources emptied the manager's lookup maps and then filled them again, so a lookup in
  between missed an installed extension (watch party media ids not translated, saved entries of a
  custom source skipped, custom source media "not found"). A reload now builds a new list and
  swaps it in atomically. Test: `TestManagerLookupsDuringReloadNeverMiss`.
- **Extension bank notifications** (`internal/extension/bank.go`): adding or removing an
  extension notified listeners from a goroutine, so a listener created just afterwards was told
  about a change it had already seen and reloaded for nothing (custom source list emptied, torrent
  search caches dropped); listeners are now notified before `Set`/`Delete` return. Unsubscribing
  closed a subscriber's channels under a different lock than senders hold, so a pending
  notification could panic with "send on closed channel"; and a full buffer blocked every later
  notification to that subscriber for good. Channels are closed under the senders' lock and
  notifications no longer block. Tests in the new `internal/extension/bank_test.go`.
## 2026-12 (debrid: releases TorBox hasn't cached yet, #74)

- **Uncached releases are added before their file list is known**
  (`internal/debrid/client/finder.go`, `stream.go`, `language_wait.go`, new
  `pending_files.go`; `internal/debrid/debrid/pending_files.go` (new);
  `internal/debrid/torbox/torbox.go`, `file_list.go`; `internal/torrents/autoselect/autoselect.go`,
  `track_select.go`): picking a release TorBox has no cache for failed after 10 s when TorBox
  couldn't read its metadata from the swarm ("torrent info timed out"), and nothing was added.
  Now the release is added and its episode file is chosen from the account's file list once
  TorBox has the metadata (10 min limit for a manual pick; the language wait's limit for "Wait
  for the release with my language", where it no longer drops the waited-for release). The
  manual pick's file choice moved to `chooseManualFile` unchanged (plus a bounds check on a
  chosen index), and its error log names the release instead of the provider's link. See
  `docs/debrid-stream-start.md`; tests in `client/pending_files_test.go`,
  `torbox/pending_files_test.go`, `autoselect/language_hints_test.go`.

## 2026-12 (provider links out of the logs, #79)

- **Logs name the release, not the provider's link** (`internal/debrid/client/finder.go`,
  `internal/torrentstream/finder.go`, `internal/torrents/autoselect/file_selection.go`): the
  "Analyzing torrent from <link>" debug line, the "Error scraping magnet link" and "Error adding
  torrent" lines, and the "could not get magnet link from <link>" error (also shown to the user)
  printed the release's provider link. For a streaming addon that is its playback URL, which can
  carry the user's private addon configuration. They now print the release's name. See
  `docs/debrid-stream-start.md`; tests in `client/provider_link_logs_test.go`,
  `torrentstream/provider_link_logs_test.go`, `autoselect/provider_link_logs_test.go`.

## 2026-12 (auto-select: never the live action instead of the anime)

- **"Is it the same work?" check** (new `internal/torrents/autoselect/identity.go`;
  `autoselect.go`, `track_select.go`; `internal/debrid/client/track_probe.go`): providers match
  releases by title and SxxEyy, so a search for an anime also returned its same-named live
  action (Yu Yu Hakusho 1992 vs the 2023 Netflix series), and the live action won when it had
  the profile's subtitle language. Every auto-select now gives each release a verdict from its
  source (anime-only indexers, anime streaming services), its name (live-action words, a year
  of another work), its length (series only: provider or MKV header vs AniList's episode
  length, ±35 %) and its pack range, before the language preferences; releases of another work
  are never auto-picked, and the pick's length is read before it is used. Without a language
  preference the debrid options are still built, so the pick is still checked. Manual picks are
  not checked.
- **Torrent results carry their source** (`internal/extension/hibike/torrent/types.go`): three
  optional fields on `AnimeTorrent`, `indexer`, `network` and `durationMs`, for extensions that
  know them. Extensions that don't set them work as before.
- **Track probe reads the length** (`internal/torrents/trackprobe/probe.go`, `cache.go`): the
  Segment Info's `Duration` (also when only the SeekHead points to it); cache v3. v1/v2 entries
  are still hits, marked `DurationUnknown`, and are only read again when the same-work check
  needs their length.
- **Franchise years** (new `internal/torrents/autoselect/identity_franchise.go`): a year in a
  series' release name before its start is accepted only when it is the start year of an
  entry reachable through AniList PREQUEL/PARENT relations (loaded through the AniList client,
  3 s limit, cached 24 h); otherwise it is another version (a remake's original). Without the
  relations, earlier years are accepted.
- See `docs/subtitle-autoselect.md` ("Is it the same work?"); tests in
  `autoselect/identity_test.go`, `autoselect/identity_franchise_test.go`, `trackprobe/probe_test.go`, `trackprobe/codec_test.go`.

## 2026-12 (TorBox: a just-added torrent not listed yet, #85)

- **Polls again on 404** (`internal/debrid/torbox/cached_link.go`, `torbox.go`): right after
  `createtorrent`, TorBox can answer `mylist?id=` with 404 `ITEM_NOT_FOUND` for a moment. The
  subtitle and length check of auto-select treated that as a final error and gave up after
  1–2 s, which also left the "is it the same work?" check without a length. A 404 there now
  counts as "not listed yet" and is polled again (up to 6 times, every 0.5 s); other errors
  still fail at once. HTTP errors from TorBox are now a typed error with the same message as
  before. Tests in `torbox/cached_link_test.go`.
