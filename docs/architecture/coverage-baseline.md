# Test coverage baseline
<!-- summary: How much of each server package the tests covered before the refactor moved code into modules (step S-03): per package, per area, the uncovered packages the refactor moves, and the tests that are skipped -->

A picture of the test coverage of every package under `internal/` taken before the refactor
([overview](overview.md)) starts moving code into modules. It answers one question: when a step
moves a package, how much of it do the tests already lock? A package with little or no coverage
gets tests that lock what it does **before** it moves, so the move can be checked.

**It is a reference, not a rule.** CI has no coverage threshold or check, and none is planned.
The numbers are not updated on every pull request; a later step may take a new picture to compare.

## How it was measured

- **Date:** 2026-12-09. **Commit:** `bbc8fef5` (`main`, after S-02).
- **Same tests as CI** (the "go test" step of the `Go (vet, test, govulncheck)` job): no build
  tags, no extra environment, the placeholder `web/` folder, and the tests in
  [`.github/scripts/known-failing-go-tests.txt`](../../.github/scripts/known-failing-go-tests.txt)
  skipped. Run in the `golang:1.27.1` image, as [CONTRIBUTING](../../CONTRIBUTING.md#go-server) shows.
- **Command** (from the repository root):

```sh
mkdir -p web && echo ok > web/placeholder.txt
skip="^($(grep -v '^#' .github/scripts/known-failing-go-tests.txt | grep . | paste -sd '|' -))$"
go test -json -skip "$skip" -coverprofile=cover.out ./internal/... > test.json   # exit code 0
go tool cover -func=cover.out | tail -n 1                                           # the total
```

- **What a number means:** the share of a package's statements that ran during **that package's
  own tests** (no `-coverpkg`). Code that only runs from another package's tests counts as not
  covered: `internal/core` shows 0 % because it has no test files of its own. The per-package
  numbers add up the statements of each package in `cover.out`; their total matches `go tool cover`.
- `internal/e2e/phase2` isn't measured: it only builds with the `e2e` tag and needs a running
  server ([phase 2 tests](../features/phase2-direct-play.md#tests)).

## Result

**Total: 43.8 %** of 124 730 statements in 147 packages (92 of them have test files).
Every package passed: no test failed, so the command's exit code was 0.

### By area

Statements weighted: a large package counts more than a small one. "At 0 %" counts packages with
code and no covered statement.

| Area | Moves to | Packages | Statements | Coverage | At 0 % |
|---|---|---:|---:|---:|---:|
| HTTP handlers | emptied into each module's `webapi` (S-08…S-19) | 1 | 32913 | 82.3 % | 0 |
| Core and startup | `internal/host` (S-06, S-19) | 3 | 2672 | 0.0 % | 3 |
| Profiles | `profiles` (S-12) | 12 | 3363 | 69.6 % | 3 |
| Debrid | `debrid` and `playback` (S-13, S-15) | 7 | 4045 | 46.5 % | 3 |
| Torrents and auto-select | `releases` (S-14) | 5 | 3790 | 87.2 % | 0 |
| Playback and transcoder | `playback` (S-15) | 13 | 11006 | 26.1 % | 5 |
| Library | `library` (S-17) | 7 | 4658 | 40.2 % | 1 |
| Catalog (AniList, metadata, platforms) | `catalog` (S-17) | 13 | 9536 | 11.8 % | 7 |
| Extensions and plugins | `extensions` (S-18) | 15 | 20847 | 33.1 % | 2 |
| Database (shared models) | split by table owner (S-12…S-20) | 3 | 1301 | 11.5 % | 1 |
| Small modules | `episodetags`, `titleindex`, `tvupdates` (S-08, S-09) | 3 | 833 | 84.9 % | 0 |
| Shared and test helpers | `internal/shared` or stays | 25 | 5077 | 32.5 % | 8 |
| Parked features | `internal/parked/<feature>` skeletons; the code is deleted (S-16) | 40 | 24689 | 19.1 % | 19 |
| **All** | | **147** | **124730** | **43.8 %** | **52** |

Without the parked features: **49.9 %** of 100041 statements. The parked code is deleted
in S-16, so its coverage doesn't matter for the moves.

### Uncovered packages that the refactor moves

Packages at 0 % or below 15 % that a step from S-06 to S-18 moves or splits, largest first. These
are the ones that need tests before their step, so the move can be checked:

| Package | Statements | Coverage | Step | Note |
|---|---:|---:|---|---|
| `internal/api/anilist` | 5934 | 3.3 % | S-17 | most tests need private fixtures or the network (skipped); 66.0 % since the characterization tests of #180 |
| `internal/core` | 2507 | 0.0 % | S-06…S-19 | emptied field by field into `internal/host` and the modules; no test files |
| `internal/library/anime` | 2044 | 12.7 % | S-17 | library collection and entries; 14 known failing tests skipped; 92.0 % since the characterization tests of #165 |
| `internal/mediastream/cassette` | 1488 | 4.5 % | S-15 | transcoder sessions and playlists |
| `internal/mediastream/transcoder` | 1087 | 0.0 % | S-15 | the transcoder `playback` keeps (#100); no test files |
| `internal/database/db` | 793 | 13.2 % | S-12…S-20 | the shared repository, split by table owner; 36.3 % before and 41.1 % after the characterization tests of #211 |
| `internal/mkvparser` | 725 | 5.5 % | S-15 | Matroska metadata and subtitles |
| `internal/util/http` | 491 | 0.0 % | S-06 | HTTP helpers, become `shared/httpx` |
| `internal/platforms/anilist_platform` | 488 | 0.0 % | S-17 | the AniList platform behind every list read and write; 99.4 % since the characterization tests of #180 |
| `internal/mediastream` | 463 | 2.4 % | S-15 | transcoder entry point |
| `internal/api/mal` | 460 | 0.0 % | S-17 | MyAnimeList client; every test is a live test (skipped) |
| `internal/debrid/alldebrid` | 445 | 0.0 % | S-13 | debrid provider; 27.9 % since the characterization tests of #202 |
| `internal/pgs` | 378 | 0.0 % | S-15 | PGS (image) subtitles |
| `internal/debrid/premiumize` | 366 | 0.0 % | S-13 | debrid provider; 36.3 % since the characterization tests of #202 |
| `internal/database/db_bridge` | 362 | 0.0 % | S-12…S-17 | typed reads and writes of several tables (auto-select profiles, playlists, local files, …); 61.2 % since the characterization tests of #211 |
| `internal/events` | 259 | 9.3 % | S-06 | WebSocket events, become `shared/events` |
| `internal/library/fillermanager` | 138 | 0.0 % | S-17 | filler data for `catalog` |
| `internal/server` | 92 | 0.0 % | S-06 | startup; no test files |
| `internal/goja/goja_runtime` | 84 | 0.0 % | S-18 | pool of JavaScript runtimes for extensions |
| `internal/profiles/history` | 64 | 0.0 % | S-12 | watch history; 98.4 % since the characterization tests of #211 |
| `internal/profiles/profilews` | 46 | 0.0 % | S-12 | profile WebSocket |
| `internal/nativeplayer` | 25 | 0.0 % | S-15 | native player events |

Well covered already, so their moves can lean on the tests: `torrents/*` (auto-select, track
probe, analyzer, availability: 87.2 %),
`episodetags` (85.6 %), `titleindex` (84.5 %),
`tvupdates` (84.1 %), `profiles` (84.4 %),
`profiles/sessions` (89.6 %), `hook` (84.5 %)
and `handlers` (82.3 %). In the middle: `debrid/client`
(61.4 %, the stream start that S-15 splits), `directstream`
(31.3 %), `videocore` (33.1 %) and
`library/playbackmanager` (62.6 %).

## Skipped tests

No test failed. Some tests didn't run; they are not fixed here (each one needs its own issue).

**Known failing, skipped by CI** (`-skip`). They already fail on a clean Seanime v3.10.5
checkout; the list says most need fixtures or a config file that Seanime keeps out of git, or a
desktop session. The cause of each one wasn't checked again in this step.

| Package | Tests | Reason |
|---|---:|---|
| `internal/api/anilist` | 4 | listed |
| `internal/goja/goja_bindings` | 1 | listed |
| `internal/handlers` | 1 | listed |
| `internal/library/anime` | 14 | listed |
| `internal/library/autodownloader` | 8 | listed; `TestComparison` depends on the date |
| `internal/library/scanner` | 7 | listed |
| `internal/local` | 4 | listed |
| `internal/notifier` | 1 | listed; needs a desktop session |
| `internal/platforms/simulated_platform` | 2 | listed |
| `internal/testutil` | 1 | listed |
| **All** | **43** | |

**Skipped by the test itself** (`t.Skip`), because what they need isn't there in CI:

| Package | Tests | Reason |
|---|---:|---|
| `internal/api/anilist` | 4 | live AniList tests and fixture recording are off |
| `internal/api/anizip` | 1 | live test, off |
| `internal/api/filler` | 1 | live test, off |
| `internal/api/mal` | 8 | live MyAnimeList tests, off |
| `internal/extension_repo` | 31 | the test config file isn't there (most); media player tests are off (2) |
| `internal/goja/goja_bindings` | 30 | live browser (chromedp) tests, off; one needs a real magnet link |
| `internal/library/anime` | 1 | Windows only |
| `internal/library/scanner` | 6 | the test config file or local files aren't there |
| `internal/matroska` | 3 | the sample `.mkv` isn't in git (2); one marked "needs refactoring" |
| `internal/mediaplayers/mpchc` | 4 | media player tests, off |
| `internal/mediastream/videofile` | 3 | `ffmpeg` isn't installed (1); two skip without a message |
| `internal/torrents/torrent` | 1 | skipped without a reason |
| `internal/util` | 1 | external network test, off |
| **All** | **94** | |

`internal/extension_repo` stands out: 31 plugin tests (the plugin system, storage, hooks, UI)
never run in CI, so its coverage is lower than its tests suggest. That matters for S-18.
**Since #164** 29 of them run in CI, offline; the two media player tests still skip
([plugin tests](../development/testing.md#plugin-tests-run-offline-164)).

## Every package

Coverage of each package's statements by its own tests. "n/a": the package has no statements
(only types or constants).

| Package | Statements | Coverage | Note |
|---|---:|---:|---|
| `internal/api/anilist` | 5934 | 3.3 % | 4 known failing skipped; 4 skipped by the test |
| `internal/api/animap` | 53 | 0.0 % | no test files |
| `internal/api/animeofflinedb` | 157 | 0.0 % | no test files |
| `internal/api/anizip` | 90 | 0.0 % | 1 skipped by the test |
| `internal/api/filler` | 95 | 0.0 % | 1 skipped by the test |
| `internal/api/mal` | 460 | 0.0 % | 8 skipped by the test |
| `internal/api/mangaupdates` | 0 | n/a |  |
| `internal/api/metadata` | 45 | 0.0 % | no test files |
| `internal/api/metadata_provider` | 390 | 29.2 % |  |
| `internal/archtest` | 322 | 93.5 % |  |
| `internal/constants` | 0 | n/a |  |
| `internal/continuity` | 324 | 81.8 % |  |
| `internal/core` | 2507 | 0.0 % | no test files |
| `internal/cron` | 73 | 0.0 % | no test files |
| `internal/customsource` | 469 | 64.8 % |  |
| `internal/database/db` | 793 | 13.2 % |  |
| `internal/database/db_bridge` | 362 | 0.0 % | no test files |
| `internal/database/models` | 146 | 30.8 % |  |
| `internal/debrid/alldebrid` | 445 | 0.0 % | no test files |
| `internal/debrid/client` | 1771 | 61.4 % |  |
| `internal/debrid/debrid` | 6 | 0.0 % | no test files |
| `internal/debrid/dummy` | 433 | 72.3 % |  |
| `internal/debrid/premiumize` | 366 | 0.0 % | no test files |
| `internal/debrid/realdebrid` | 363 | 14.0 % |  |
| `internal/debrid/torbox` | 661 | 64.6 % |  |
| `internal/directstream` | 2039 | 31.3 % |  |
| `internal/discordrpc/client` | 75 | 0.0 % | no test files; parked: Discord |
| `internal/discordrpc/ipc` | 38 | 15.8 % | parked: Discord |
| `internal/discordrpc/presence` | 587 | 10.4 % | parked: Discord |
| `internal/doh` | 16 | 0.0 % |  |
| `internal/episodetags` | 361 | 85.6 % |  |
| `internal/events` | 259 | 9.3 % |  |
| `internal/extension` | 405 | 10.4 % |  |
| `internal/extension/hibike` | 0 | n/a | no test files |
| `internal/extension/hibike/customsource` | 0 | n/a | no test files |
| `internal/extension/hibike/manga` | 0 | n/a | no test files |
| `internal/extension/hibike/onlinestream` | 0 | n/a | no test files |
| `internal/extension/hibike/torrent` | 0 | n/a | no test files |
| `internal/extension/hibike/tracker` | 0 | n/a | no test files |
| `internal/extension_playground` | 257 | 92.2 % | parked: extension playground |
| `internal/extension_repo` | 2480 | 28.9 % | 31 skipped by the test |
| `internal/extension_repo/prompt` | 127 | 89.0 % |  |
| `internal/goja/goja_bindings` | 2773 | 42.7 % | 1 known failing skipped; 30 skipped by the test |
| `internal/goja/goja_runtime` | 84 | 0.0 % | no test files |
| `internal/handlers` | 32913 | 82.3 % | 1 known failing skipped |
| `internal/hook` | 2442 | 84.5 % |  |
| `internal/hook_resolver` | 7 | 0.0 % | no test files |
| `internal/icon` | 0 | n/a | no test files |
| `internal/library/anime` | 2044 | 12.7 % | 14 known failing skipped; 1 skipped by the test |
| `internal/library/autodownloader` | 1384 | 17.0 % | 8 known failing skipped; parked: auto-downloader |
| `internal/library/autoscanner` | 196 | 54.1 % | parked: scanner (after S-14) |
| `internal/library/filesystem` | 121 | 48.8 % |  |
| `internal/library/fillermanager` | 138 | 0.0 % | no test files |
| `internal/library/playbackmanager` | 1298 | 62.6 % |  |
| `internal/library/scanner` | 3130 | 33.8 % | 7 known failing skipped; 6 skipped by the test; parked: scanner (after S-14) |
| `internal/library/summary` | 142 | 14.1 % |  |
| `internal/library_explorer` | 428 | 2.8 % | parked: library explorer |
| `internal/local` | 1728 | 0.0 % | 4 known failing skipped; parked: offline mode |
| `internal/manga` | 1762 | 37.9 % | parked: manga |
| `internal/manga/downloader` | 422 | 44.1 % | parked: manga |
| `internal/manga/providers` | 645 | 53.6 % | parked: manga |
| `internal/matroska` | 1483 | 74.8 % | 3 skipped by the test |
| `internal/matroska/example/extracter` | 401 | 0.0 % | no test files |
| `internal/matroska/example/seeker` | 53 | 0.0 % | no test files |
| `internal/mediacore` | 437 | 54.5 % |  |
| `internal/mediaplayers/iina` | 452 | 2.7 % | parked: desktop players (last) |
| `internal/mediaplayers/mediaplayer` | 892 | 0.0 % | no test files; parked: desktop players (last) |
| `internal/mediaplayers/mpchc` | 167 | 0.0 % | 4 skipped by the test; parked: desktop players (last) |
| `internal/mediaplayers/mpv` | 593 | 13.8 % | parked: desktop players (last) |
| `internal/mediaplayers/mpvipc` | 189 | 20.1 % | parked: desktop players (last) |
| `internal/mediaplayers/vlc` | 218 | 0.0 % | no test files; parked: desktop players (last) |
| `internal/mediastream` | 463 | 2.4 % |  |
| `internal/mediastream/cassette` | 1488 | 4.5 % |  |
| `internal/mediastream/transcoder` | 1087 | 0.0 % | no test files |
| `internal/mediastream/videofile` | 409 | 24.4 % | 3 skipped by the test |
| `internal/mkvparser` | 725 | 5.5 % |  |
| `internal/mpvcore` | 454 | 41.0 % | parked: desktop players (last) |
| `internal/nakama` | 4299 | 9.2 % | parked: Nakama (last) |
| `internal/nativeplayer` | 25 | 0.0 % | no test files |
| `internal/notification` | 0 | n/a | no test files |
| `internal/notifier` | 52 | 48.1 % | 1 known failing skipped |
| `internal/onlinestream` | 408 | 28.7 % | parked: online streaming |
| `internal/onlinestream/providers` | 0 | n/a | no test files; parked: online streaming |
| `internal/pgs` | 378 | 0.0 % | no test files |
| `internal/platforms/anilist_platform` | 488 | 0.0 % | no test files |
| `internal/platforms/offline_platform` | 208 | 0.0 % | no test files; parked: offline mode |
| `internal/platforms/platform` | 0 | n/a | no test files |
| `internal/platforms/shared_platform` | 1355 | 38.0 % |  |
| `internal/platforms/simulated_platform` | 990 | 0.0 % | 2 known failing skipped; parked: offline mode |
| `internal/player` | 3 | 0.0 % | no test files |
| `internal/playlist` | 591 | 77.3 % |  |
| `internal/plugin` | 6025 | 34.5 % |  |
| `internal/plugin/ui` | 6504 | 10.8 % |  |
| `internal/profiles` | 634 | 84.4 % |  |
| `internal/profiles/avatars` | 64 | 79.7 % |  |
| `internal/profiles/history` | 64 | 0.0 % | no test files |
| `internal/profiles/importer` | 267 | 76.4 % |  |
| `internal/profiles/localplatform` | 1032 | 82.6 % |  |
| `internal/profiles/metadata` | 315 | 47.3 % |  |
| `internal/profiles/profilestest` | 156 | 0.0 % | no test files |
| `internal/profiles/profilews` | 46 | 0.0 % | no test files |
| `internal/profiles/router` | 150 | 58.7 % |  |
| `internal/profiles/sessions` | 279 | 89.6 % |  |
| `internal/profiles/settings` | 291 | 55.7 % |  |
| `internal/profiles/store` | 65 | 75.4 % |  |
| `internal/report` | 288 | 0.0 % | no test files; parked: error reports |
| `internal/security` | 44 | 45.5 % |  |
| `internal/server` | 92 | 0.0 % | no test files |
| `internal/testmocks` | 301 | 28.6 % |  |
| `internal/testutil` | 237 | 62.9 % | 1 known failing skipped |
| `internal/titleindex` | 277 | 84.5 % |  |
| `internal/torrent_clients/builtin_client` | 961 | 39.1 % | parked: torrent clients |
| `internal/torrent_clients/qbittorrent` | 147 | 0.0 % | no test files; parked: torrent clients |
| `internal/torrent_clients/qbittorrent/application` | 23 | 0.0 % | no test files; parked: torrent clients |
| `internal/torrent_clients/qbittorrent/log` | 17 | 0.0 % | no test files; parked: torrent clients |
| `internal/torrent_clients/qbittorrent/model` | 58 | 0.0 % | no test files; parked: torrent clients |
| `internal/torrent_clients/qbittorrent/rss` | 47 | 0.0 % | no test files; parked: torrent clients |
| `internal/torrent_clients/qbittorrent/search` | 76 | 0.0 % | no test files; parked: torrent clients |
| `internal/torrent_clients/qbittorrent/sync` | 15 | 0.0 % | no test files; parked: torrent clients |
| `internal/torrent_clients/qbittorrent/torrent` | 265 | 0.0 % | no test files; parked: torrent clients |
| `internal/torrent_clients/qbittorrent/transfer` | 31 | 0.0 % | no test files; parked: torrent clients |
| `internal/torrent_clients/qbittorrent/util` | 136 | 0.0 % | no test files; parked: torrent clients |
| `internal/torrent_clients/torrent_client` | 583 | 4.8 % | parked: torrent clients |
| `internal/torrent_clients/transmission` | 57 | 0.0 % | no test files; parked: torrent clients |
| `internal/torrents/analyzer` | 116 | 89.7 % |  |
| `internal/torrents/autoselect` | 2378 | 88.5 % |  |
| `internal/torrents/availability` | 197 | 88.3 % |  |
| `internal/torrents/torrent` | 505 | 81.2 % | 1 skipped by the test |
| `internal/torrents/trackprobe` | 594 | 85.9 % |  |
| `internal/torrentstream` | 1717 | 14.6 % | parked: torrent streaming |
| `internal/tvupdates` | 195 | 84.1 % |  |
| `internal/updater` | 746 | 41.6 % | parked: updater |
| `internal/user` | 10 | 0.0 % | no test files |
| `internal/util` | 1396 | 30.4 % | 1 skipped by the test |
| `internal/util/comparison` | 227 | 61.2 % |  |
| `internal/util/crashlog` | 48 | 0.0 % | no test files |
| `internal/util/filecache` | 298 | 33.9 % |  |
| `internal/util/goja` | 353 | 2.8 % |  |
| `internal/util/http` | 491 | 0.0 % | no test files |
| `internal/util/image_downloader` | 271 | 53.5 % |  |
| `internal/util/limiter` | 22 | 0.0 % | no test files |
| `internal/util/parallel` | 47 | 55.3 % |  |
| `internal/util/proxies` | 51 | 0.0 % | no test files |
| `internal/util/result` | 203 | 0.0 % | no test files |
| `internal/util/torrentutil` | 426 | 46.5 % |  |
| `internal/vendor_habari` | 0 | n/a | no test files |
| `internal/videocore` | 2018 | 33.1 % |  |
