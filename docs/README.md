# Garceslab Anime documentation

All documentation of the Garceslab Anime **server and web interface** lives in this folder.
The TV app has its own docs in
[garceslab-anime-tv/docs](https://github.com/YTvictorworld/garceslab-anime-tv/tree/main/docs).

Garceslab Anime is derived from Seanime (© 5rahim and contributors) and Seanime Tenji (© AlkindiX
and contributors), under the GPL-3.0; see [Credits & License](../README.md#credits--license).
It is published only for self-hosting with LG webOS TVs: there is no hosted service.

The pages are grouped by topic, one folder per topic. The tables below are generated from each
page's header ([Adding or moving a page](#adding-or-moving-a-page)); don't edit them by hand.

## Getting started

Setting up the server and the TV app.

<!-- BEGIN GENERATED INDEX: getting-started -->

| Page | What it covers |
|---|---|
| [Configuration](getting-started/configuration.md) | Every environment variable Garceslab Anime adds, with defaults |
| [Self-hosting Garceslab Anime with an LG webOS TV](getting-started/self-hosting-webos.md) | The example compose file and the services it starts (server, optional translation model and GPU thermometer), server password, installing the TV app, first run, profiles, PINs, optional AniList import, troubleshooting |
| [Video conversion, lower qualities and subtitle recognition: the owner's guide](getting-started/video-conversion.md) | Setting up the server for browser playback away from home: the NVIDIA card in compose.yaml, the Video conversion settings (limit and heat), what runs on the CPU and the GPU and when it stops for heat, disk use, OCR of image subtitles with Tesseract, the log lines and messages, and how to check each part |

<!-- END GENERATED INDEX: getting-started -->

## Features

What Garceslab Anime adds to Seanime, and how each feature behaves.

<!-- BEGIN GENERATED INDEX: features -->

| Page | What it covers |
|---|---|
| [Watching torrent and debrid streams in the browser](features/browser-playback.md) | The browser plays torrent and debrid streams in the page: as they are when it can, and for debrid streams repackaged or converted by the server with a quality menu (Original, 1080p, 720p, 480p, Auto; Auto away from home); checks first and explains when it can't, under the server's existing access rules (the tailnet counts as home); which formats play in Chrome, Edge and Firefox |
| [Catalog cache: AniList answers from memory and catalog-cache.db first](features/catalog-cache.md) | The two-level, cache-first AniList cache of catalog data (memory LRU and catalog-cache.db): what it keeps, for how long, and how to watch it |
| [Resume position of each episode](features/episode-resume-positions.md) | The per-episode resume positions of the current profile (GET /api/v1/continuity/episodes), for the TV to resume every episode where it was left |
| [Episode tags: CANON / FILLER / RECAP / MIX](features/episode-tags.md) | CANON / FILLER / RECAP / MIX episode tags from MyAnimeList data, providers and caching |
| [What extensions may reach on the network](features/extension-network-access.md) | The allowed domains of an extension's fetch, how redirects are checked, private and local addresses, and TLS certificate checks |
| [File chooser errors](features/file-chooser-errors.md) | Why a release's file list can't be shown: the machine codes (errorCode, retryable, details) of the file chooser routes, and what clients do with each |
| [Image subtitles to text (OCR)](features/image-subtitle-ocr.md) | A release whose wanted subtitles are only images (PGS) gets a text track read by Tesseract on the server, once per file: "English (OCR, automatic)" in the players, and a source for the translation; signs skipped, low-confidence lines dropped, one thread at low priority, waits when the CPU is hot |
| [Phase 2: up to three people watching at once (direct play)](features/phase2-direct-play.md) | Up to three viewers at once: direct play of debrid streams, viewer sessions, "Now watching", limits, tests |
| [Profiles and extensions (plugins)](features/profiles-extensions.md) | Which profile a plugin's list reads and writes act for (the owner of the playback), when they are refused, writing plugins for profiles |
| [Profiles, phase 3: AniList-like features](features/profiles-phase3.md) | Favourites, entry editor, custom lists, stats, private import: endpoints and export format |
| [Profiles](features/profiles.md) | "Who's watching?", avatars, PINs, your own profile and viewing preferences, per-profile data and player preferences, AniList import and JSON export, Recent changes |
| [Release search requests and rate limits](features/release-search-requests.md) | How the server shares one search request between resolutions, devices and profiles, caches empty results, pauses after a rate limit, and the SEARCH_RATE_LIMITED error clients get |
| [Subtitle-aware auto-select](features/subtitle-autoselect.md) | Auto-select that never plays another show with the same name (a live action) and prefers releases with the profile's subtitle language (probed tracks and hints in release names, releases TorBox hasn't cached yet); finding the episode file in season-named and single-file debrid releases; track codecs and the `trackprobe-stats` report |
| [Automatic subtitle translation: implementation plan](features/subtitle-translation-implementation.md) | How the subtitle translation plan (with its six addenda) maps onto the module architecture: the subtranslate module, its database, the events from playback and library, "prepare the next episode" (#76), the steps and their tests |
| [Automatic Spanish subtitles](features/subtitle-translation.md) | Spanish subtitles translated on your own server by a local language model when a file has none: how it works, running the GPU container, settings, the API for the TV, privacy and limits |
| [Search as you type (title index)](features/title-search.md) | Search as you type with the local title index (anime-offline-database, ODbL) |
| [Watching any stream in the browser and on the TV: the plan](features/transcoder-implementation.md) | Implementation plan for issue #100, the whole design: device profiles, a direct / remux / audio / full decision ladder, lower qualities (1080p, 720p, 480p, Auto) converted on the GPU for slow connections, an owner-set limit of simultaneous conversions shared with translation, device-aware auto-select ranking, OCR of image subtitles into text; PR 1 and PR 2 (the server and the browser) are done, the TV (PR 3) is next |
| [TV app updates (optional)](features/tv-updates.md) | Optional TV app updates confirmed from the web or the TV: the updater URL and token, the server and updater APIs, the playback check, security |
| [Watching episodes in the web player](features/web-episode-watching.md) | The web player's episode flow, with the TV's rules: every episode resumes from its own position, an episode counts as watched at its credits or 85 % (retried until the server confirms), the watched eye on episode rows and in the player, "Mark as watched and continue", Skip filler and recaps, and the Up next card |
| [Web: seasons row, time zone and live refresh](features/web-seasons-and-time-zone.md) | The web anime page's seasons row, the per-profile Time zone setting for airing times, Upcoming cards like the TV's, the tag pill in the player and the refresh after a reconnect |
| [Each browser tab is its own device](features/web-tabs-as-devices.md) | Why two tabs of the web app don't play each other's episodes, how a tab gets its own signed client id, and what it changes for viewers, profiles and security. |

<!-- END GENERATED INDEX: features -->

## Architecture

How the server is put together, and the rules CI checks about it.

<!-- BEGIN GENERATED INDEX: architecture -->

| Page | What it covers |
|---|---|
| [Architecture test (`internal/archtest`)](architecture/archtest.md) | The architecture test: the module rules CI checks (layers, contracts between modules, who uses the database), the inherited exceptions that can only shrink, what to do when it fails |
| [Test coverage baseline](architecture/coverage-baseline.md) | How much of each server package the tests covered before the refactor moved code into modules (step S-03): per package, per area, the uncovered packages the refactor moves, and the tests that are skipped |
| [Database migrations](architecture/database-migrations.md) | How the server's SQLite files get their tables: versioned migrations per module in schema_versions, version 1 as a snapshot of the old schema, adding a migration, and trying the migrations on a copy of a real data folder |
| [Debrid stream start: steps and timings](architecture/debrid-stream-start.md) | What a debrid stream start does step by step, file lists from TorBox's cache, file IDs, and the per-step timing log line |
| [Architecture overview and the refactor plan](architecture/overview.md) | Where the server is going: modules with layers and contracts, the dependency rule, the order of the refactor steps, how unused features are parked and which ones are |

<!-- END GENERATED INDEX: architecture -->

## Development

Working on the code: generated types, tests and dependencies.

<!-- BEGIN GENERATED INDEX: development -->

| Page | What it covers |
|---|---|
| [Codegen: the generated API types](development/codegen.md) | The generated API types of the web and the TV: running codegen, how type names are chosen (by import path for `internal/modules`), adding a module, regenerating the AniList client, the "Stable codegen" CI check |
| [Dependencies and updates](development/dependencies.md) | Dependabot updates, the chromedp v0.24 migration of the extensions' `ChromeDP` API with its tests, the image's pinned jellyfin-ffmpeg (NVIDIA driver needs) and Tesseract OCR packages |
| [Generated test videos](development/test-videos.md) | Small generated test videos for every format the server and the players handle (H.264, Hi10p, HEVC, AC-3, E-AC-3, DTS, TrueHD, FLAC 5.1, ASS, SRT, PGS, no seek index), how to make them, the test that checks them and the web's copy of their headers |
| [Go tests](development/testing.md) | Go tests: the known-failing list, data races and the race detector, keeping tests deterministic, characterization tests of startup, settings and playback, the playlist / media player flake (#10), custom sources during an extension reload (#72), SQLite "disk I/O error (5898)" under load (#162), panics in playback background goroutines (#336) |

<!-- END GENERATED INDEX: development -->

Outside this folder:

| Page | What it covers |
|---|---|
| [CONTRIBUTING.md](../CONTRIBUTING.md) | Issue first, the pull request checklist and the "(WIP)" rule, self-review before pushing, where code goes (modules, contracts, parking), squash merges and Conventional Commit PR titles that users understand, running the checks |
| [AGENTS.md](../AGENTS.md) | Guide for AI coding agents: layout, refactor rules, self-review, commands, checks, screenshots, privacy |
| [DEVELOPMENT_AND_BUILD.md](../DEVELOPMENT_AND_BUILD.md) | Building from source (inherited from Seanime) |
| [internal/modules/profiles/HOOKS.md](../internal/modules/profiles/HOOKS.md) | Every place where the profiles feature touches Seanime code |
| [MODIFICATIONS.md](../MODIFICATIONS.md) | Every change compared with Seanime v3.10.5, with dates (GPL-3.0 §5a): an index of [modifications/](../modifications/), one file per change grouped by topic ([how to add one](../modifications/README.md)) |
| [NOTICE](../NOTICE) | Copyright, licences and third-party data |

## Releases

Versions and how a release is cut.

<!-- BEGIN GENERATED INDEX: releases -->

| Page | What it covers |
|---|---|
| [Releasing](releases/releasing.md) | Versions (1.0.0 onwards, server and TV together), cutting a release with the workflow, verifying it, rolling back |

<!-- END GENERATED INDEX: releases -->

## Adding or moving a page

- A page goes in the topic folder that fits it, `docs/<topic>/<page>.md`, with an English file
  name in lower case with hyphens. A new topic is a new folder plus a section here with its two
  `GENERATED INDEX` marker lines.
- It starts with a two-line header, the title and a one-line summary for the tables above:

  ```markdown
  # Episode tags: CANON / FILLER / RECAP / MIX
  <!-- summary: CANON / FILLER / RECAP / MIX episode tags from MyAnimeList data, providers and caching -->
  ```

- Screenshots go in [images/](images/), linked from a page as `../images/<name>.webp`. They come
  from test setups with made-up profiles; anime titles and art are AniList's public data.
- Then run `scripts/docs-index.sh` (rewrites the tables) and `scripts/links-check.sh` (finds
  links and `docs/...` paths that point nowhere, for example after moving a page). CI runs both.

## Roadmap

- **1.0 release:** prebuilt server images on GHCR and the `.ipk` on the TV repository's
  GitHub Releases, each built from a git tag ([how](releases/releasing.md)).
- **Self-hosted subtitle translation (in progress):** Spanish subtitles made on your own server
  by a local language model when a file has none; nothing is sent to a third-party service
  ([the feature](features/subtitle-translation.md), [the implementation plan](features/subtitle-translation-implementation.md)).
  The TV app's part comes in its own pull request.
- **Own app id for the TV app** (it still installs as `app.seanime.tenji`).
