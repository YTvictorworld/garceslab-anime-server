# Garceslab Anime server: guide for AI coding agents

This file is for AI coding agents (and humans who like checklists). The human guide is
[CONTRIBUTING.md](CONTRIBUTING.md); the rules are the same.

## What this is

Garceslab Anime is a hard fork of **Seanime v3.10.5** (© 5rahim and contributors, GPL-3.0): a
self-hosted anime media server in Go with a React web interface (`seanime-web/`). It adds local
profiles, up to three viewers at once with direct play on LG webOS TVs, subtitle-aware
auto-select, a local title index, episode tags and more. The TV app is a separate repository
(`garceslab-anime-tv`, derived from Seanime Tenji). The code is **not our property**: keep every
copyright and license notice, and log meaningful changes to Seanime code: one new file per change
in `modifications/<topic>/<YYYY-MM>-<slug>.md`, then run `scripts/modifications-index.sh` to
update the list in `MODIFICATIONS.md` (rules and template: `modifications/README.md`).

Start with [docs/README.md](docs/README.md): it lists every doc, grouped by topic. The server is
being refactored into modules, step by step: read
[docs/architecture/overview.md](docs/architecture/overview.md) before you add or move code.

## Where things are

| Area | Path |
|---|---|
| Profiles (service, PINs, tokens, middleware, settings, playback lane, the profile export, avatars, the profile endpoints) | the module: `internal/modules/profiles/` (`module.go`; contracts in `contracts/` (import it as `profiles`), `contracts/sessions`, `contracts/settings`; see its `README.md`), hooks listed in `internal/modules/profiles/HOOKS.md`. profiles.db's schema is one versioned list per module since S-20 (`infrastructure/sqlite/schema.go` of profiles, library and catalog; `internal/modules/profiles/infrastructure/store` keeps the old list for files made before; see `docs/architecture/database-migrations.md`) and the metadata snapshots service `internal/profiles/metadata` (the table's code is the catalog's `infrastructure/sqlite`); host opens profiles.db through `internal/shared/sqlitex` |
| Viewer sessions (three slots) | `internal/modules/profiles/application/sessions/` (types in `contracts/sessions`), "Now watching" in `internal/modules/profiles/webapi/profiles_viewers.go`; the playback side (starting a debrid stream with its slot, the registry ↔ lane and debrid glue) and the per-device manual tracking are the playback module's (`application/viewersessions`, `application/manualtracking`); the websocket disconnect grace is the system module's (`internal/modules/system/webapi/websocket_viewers.go`) |
| Playback (debrid streams per client, the players, per-device manual tracking) | the module: `internal/modules/playback/` (`module.go`; the `Streams`/`DebridClient` contract in `contracts/`, import it as `playback`; the Matroska types in `contracts/matroska`; the debrid stream start in `application/debridstream/` (`start_stream.go`, `cancel_stream.go`, `slots.go`, `language_wait.go`, `start_run.go`), walking the start's state machine and its waits in `domain/` (`startstream.go`, `startpolicy.go`); the manual tracking in `application/manualtracking/` and its routes in `webapi/playback_manager.go`; the players in `infrastructure/{directstream,videocore,mediacore,nativeplayer,matroska}`; see its `README.md`). the viewer sessions' debrid start in `application/viewersessions/` (routes `webapi/debrid.go`); the playlist manager in `application/playlist/`; the transcoder in `infrastructure/transcoder/` (was `internal/mediastream`, with `cassette` and `videofile`; its media container and media information types in `contracts/mediastream` and `contracts/videofile`); the direct stream routes in `webapi/directstream.go`. Legacy code uses the players and the transcoder through the player port `internal/player/ports.go` (`Transcoder`). The transcoder, video core, playlist and torrent streaming routes are the module's `Web` (`webapi/web.go`, `mediastream.go`, `videocore.go`, `playlist.go`, `torrentstream.go`); the debrid settings and account torrent routes are the debrid module's (`internal/modules/debrid/webapi/debrid.go`) |
| Debrid services (TorBox, Real-Debrid, AllDebrid, Premiumize, dummy) | the module: `internal/modules/debrid/` (`module.go`; the `Provider` and `ProviderFactory` contracts in `contracts/`, import it as `debrid`; the adapters in `infrastructure/<service>/`; its table `debrid_transfer_hashes` in `infrastructure/sqlite/`). its other tables (`debrid_settings`, `dummy_debrid_settings`, `debrid_torrent_items`) in the same `infrastructure/sqlite` since S-19 (c) (see `internal/modules/debrid/README.md`) |
| Releases (auto-select, subtitle-aware track probe, finding the episode's file in a release, episode availability) | the module: `internal/modules/releases/` (`module.go`; contract in `contracts/`, import it as `releases`; `application/{autoselect,trackprobe,analyzer,availability,matching}`; the subtitle-aware step is `application/autoselect/track_select.go`); see its `README.md` |
| Title index (search as you type) | the module: `internal/modules/titleindex/` (`module.go`; route in `webapi/search_suggest.go`) |
| TV app updates (proxy to the optional updater) | the module: `internal/modules/tvupdates/` (`module.go`; routes in `webapi/tv_updates.go`) |
| Episode tags (the first module) | `internal/modules/episodetags/` (`module.go` wires it; layers as in [the overview](docs/architecture/overview.md#the-first-module-episode-tags)) |
| Extensions (installing, loading and listing extensions and plugins, their routes; the extension and plugin types, the extension bank, hook event base) | the module: `internal/modules/extensions/` (`module.go`; contracts in `contracts/` (import it as `extension`), with the `Repository` contract core uses; the extension repository in `application/extensionrepo/` (package `extension_repo`, with the plugin type definitions `goja_plugin_types/`); the plugin API in `application/plugin/` (was `internal/plugin`; its UI `plugin/ui`, package `plugin_ui`, and prompt manager `plugin/prompt`; the plugin app context comes from the repository, core gives it the app's modules through `ExtensionsParts.SetPluginModules`); the JavaScript runtime in `application/gojaruntime/` (package `goja_runtime`, the VM pools; its `Manager.RuntimeLock(vm)` is the lock of each VM) and its bindings in `application/gojabindings/` (package `goja_bindings`: fetch, ChromeDP, crypto…; were `internal/goja`); the helpers they share in `application/gojautil/` (schedulers, runtime queue, `RuntimeLocks`, `$await`; was `internal/util/goja`); the extension bank (`extension.UnifiedBank`, an interface) in `application/bank/`, its change notices on the server's event bus; the plugins' storage table in `infrastructure/sqlite/`; the `/api/v1/extensions` routes in `webapi/extensions.go`; see its `README.md`). The module creates the server's hook manager (`HookManager()`; core passes it to everything that triggers a plugin hook, options field `HookManager`; no global since S-18b (d), no fallback since S-18b (e)); its types are `contracts/hook` (package `hook`, was `internal/hook`; with the test recorder `hook/hooktest`) |
| Catalog (AniList types, client, cache, platform, custom sources) | the module: `internal/modules/catalog/` (`module.go`; the `Catalog` contract in `contracts/`; AniList types in `contracts/anilist/`, generated, regenerate with `scripts/anilist-gqlgen.sh`; metadata types in `contracts/metadata/`; the `Platform` interface and its hook events in `contracts/platform/`; the auto-select and auto-downloader profile types in `contracts/anime/`; the two-level, cache-first AniList cache of catalog data in `infrastructure/catalogcache/`, `catalog-cache.db`). Still outside the module (legacy code builds or calls them): the client `internal/catalog/anilistapi/`, the cache layer `internal/catalog/anilistcache/`, the AniList platform `internal/catalog/anilist_platform/`, the custom sources `internal/catalog/customsource/`, `NormalizedMedia` and the schedule items `internal/catalog/anime/`, the episode metadata provider `internal/catalog/metadata_provider/`, the filler manager `internal/catalog/fillermanager/`; the catalog's tables' code in `infrastructure/sqlite/` (seanime.db's and `media_snapshots`, since S-19 (c)); the test fixture client `internal/testutil/anilistfixture/` (see `internal/modules/catalog/README.md`) |
| Library (watch history and "continue watching", the progress written to a profile's list) | the module: `internal/modules/library/` (`module.go`; contracts in `contracts/continuity` (`Manager`), `contracts/progress.go` (`Progress`) and `contracts/history`; the manager in `application/continuity`; the per-profile history store in `infrastructure/sqlite`). The per-profile lists (entries, custom lists, favourites, activity log, list imports: contract `contracts/lists`, implementation `infrastructure/{localplatform,router,importer}`) and the playlist queries (`infrastructure/playlists`) moved in S-17d; the per-profile list endpoints are its `webapi/` since S-12; the profile export's format is in `internal/modules/profiles/application/importer` (see `internal/modules/library/README.md`) |
| Anime library entries (episodes, entries, collections, missing/upcoming episodes, playlists: everything that holds a `LocalFile`) | `internal/library/entries/` (package `anime`; provisional, outside the `library` module until `LocalFile` becomes a `releases` type, after S-14); `LocalFile` itself is `internal/releases/localfile/`. The local library scanner that created them is parked (`internal/parked/scanner`, S-16b) |
| Startup (composition root) | `internal/host/` (`run.go`; modules list in `modules.go`; the background jobs of `internal/cron` get `core.App` through the adapter in `cron_jobs.go`; the mobile server (`mobile/`) is built and run through `mobile.go`); `main.go` only calls `host.Run` |
| HTTP routes | every route is a module's: its `Routes`, or the `Web` routes (`NewWeb`) of the modules whose routes were `internal/handlers`' until S-19 (b) (catalog, library, playback, debrid, releases), mounted by `internal/host` (`routes.go`: the server-wide middleware and the `/api/v1` group; `web_modules.go`: those modules); they read `core.App` through `internal/host/legacyapp` and use each other through ports |
| Security, system and settings routes | `internal/modules/security/` (password, features and client identity checks, CORS, strict mode, the privileged guards in `webapi/guards.go`, the AniList login), `internal/modules/system/` (status, logs, app updates, docs, video and image proxy, the event websocket; the features that can be switched off in `contracts/features`), `internal/modules/settings/` (settings, first setup, theme) |
| Shared technical code (no business rules) | `internal/shared/` (`httpx`, `logging`, `eventbus`, `settings`, `sqlitex` to open a SQLite file, `assfmt` to split Matroska ASS/SSA lines by their track's Format) |
| The app database (seanime.db) | each table's code is its owner module's `infrastructure/` (table → owner: `internal/archtest/table_owners.txt`); `internal/host/seanimedb` opens the file, runs its migrations (each module registers its tables: `SeanimeDBTables()` in the root's `database.go`) and builds the legacy code's `internal/database/db.Database` (no GORM) from the modules' parts; the models that are also API types stay in `internal/database/models` (see `docs/architecture/database-migrations.md`) |
| Web interface | `seanime-web/src/` |
| Generated API types (web and TV) | `codegen/` (run it after changing handlers; CI checks the committed files, see `docs/development/codegen.md`) |
| New code: one module per feature | `internal/modules/<module>/` with `contracts/`, `domain/`, `application/`, `infrastructure/`, `webapi/`, `module.go` (only the layers it needs); see [Where code goes](CONTRIBUTING.md#where-code-goes) |
| Parked features (switched-off skeletons) | `internal/parked/<feature>/`; see [Parking a feature](CONTRIBUTING.md#parking-a-feature) |
| Module rules (architecture test) | `internal/archtest/` (part of `go test ./...`; never add to `legacy_allowlist.txt`, see `docs/architecture/archtest.md`) |
| Docs | `docs/<topic>/<page>.md`, screenshots in `docs/images/` (index: `docs/README.md`, generated) |

## The workflow you must follow

1. **Issue first.** Every change has an issue; the PR description says `Closes #N`.

   If your change covers only part of an issue, don't write `Part of #N` (the PR ready check
   doesn't accept it, and `Closes #N` would close the whole issue too early). Use a
   **sub-issue**: create one under the parent issue for exactly your scope (GitHub → the parent
   issue → Sub-issues → Create sub-issue, or ask a maintainer), and write `Closes #<sub-issue>`
   in the PR. The parent issue closes when all its sub-issues are done.

2. **Tests in every PR, including regression tests.** A bug fix adds a test that fails before
   the fix and passes after it (run it both ways). A feature adds tests that lock its behaviour.
3. **Docs in every PR**, in `./docs`. A page lives in a topic folder, `docs/<topic>/<page>.md`
   (English, lower case with hyphens), and starts with a two-line header: `# <Title>`, then
   `<!-- summary: <one line> -->`. The tables in `docs/README.md` are generated from it: run
   `scripts/docs-index.sh` after adding, moving or retitling a page, and `scripts/links-check.sh`
   to find the links that the move broke (details in `docs/README.md`, "Adding or moving a page").
4. **The "(WIP)" rule.** Open the PR as a **draft** with a title starting with `(WIP)`. Only when
   every item of the checklist in `.github/pull_request_template.md` is ticked and every CI job
   is green may you remove `(WIP)` and mark it ready. The `PR ready (WIP rule)` workflow
   (`.github/workflows/pr-ready.yml`, logic in `.github/scripts/pr-ready.sh`) fails otherwise.
   Never tick a box you didn't verify; write "n/a" next to a box that doesn't apply.
5. **The PR title is a Conventional Commit** (`type(scope): description`, imperative, English,
   no `(WIP)` once ready). PRs are **squash-merged** only, so the title becomes the single
   commit on `main` (GitHub appends ` (#N)`); the `PR ready` check validates it. Allowed
   types: `feat`, `fix`, `docs`, `test`, `ci`, `build`, `chore`, `refactor`, `perf`, `style`,
   `revert`, `deps`. Commits inside the PR can be WIP; to resolve conflicts, merge `main` into
   the branch (no rebase or force-push needed). Details:
   [CONTRIBUTING.md](CONTRIBUTING.md#merging-squash-only).
   **Write the description for the person using the app**: what they notice, in everyday
   words, understandable without reading the code or the issue. No function, file or module
   names and no internal jargon ("completion saves", "cluster header", "paced reads", "lane",
   "RTD3"). Internal PRs (`ci`, `test`, `build`, `refactor`, `docs`) use plain words too. Put
   the technical detail in the PR body. Bad → good:
   - `fix(player): retry failed episode completion saves until the server confirms them`
     → `fix(player): finished episodes are always marked as watched, even if saving fails the first time`
   - `perf(player): start direct play without waiting on paced header, subtitle and font reads`
     → `perf(player): episodes start playing faster`
   - `fix(autoselect): rank preferred subtitle languages and count only text tracks`
     → `fix(autoselect): prefer releases that really have subtitles in your language`
6. **Self-review before every push.** Review your own diff against the base branch. Reproduce
   each suspected bug (a failing test, or else a concrete command); fix the real ones with a
   regression test; dismiss the ones you can't reproduce. Push only when the review is done and
   the tests pass, judging by the **real exit code** of each command, not a summary or a cut-off
   output. Fill in the PR's "Self-review" section (found / reproduced and fixed / dismissed and
   why) and tick its box; the PR ready check requires both. Details:
   [Self-review before you push](CONTRIBUTING.md#self-review-before-you-push).
7. Don't push, merge or open PRs unless the maintainer asked you to.

## Refactor rules (where code goes)

The rules, with the reasons, are in [CONTRIBUTING.md](CONTRIBUTING.md#where-code-goes); the plan
is in [docs/architecture/overview.md](docs/architecture/overview.md). In short:

- New features go in a module under `internal/modules/`, not in `internal/core`
  (`internal/handlers` is gone since S-19 (b)); nothing new uses `*core.App`. Wire the module in
  `internal/host/modules.go` (its `New(deps)` returns a `host.Module`); use `internal/shared`
  (`httpx`, `logging`, `eventbus`, `settings`) for answers, logs, events between modules and the
  settings store (passed in, never read from a global such as `db.CurrSettings`).
- **A module uses another only through its `contracts` package**, and only its own
  `infrastructure` touches its tables. `internal/archtest` fails CI otherwise; never add a line to
  `legacy_allowlist.txt` (see [docs/architecture/archtest.md](docs/architecture/archtest.md)).
- **A refactor PR adds no features and changes no behaviour**: a bug found on the way gets its
  own issue and `fix` PR. The generated API types must not change. Move files with `git mv` and
  change little; any rewrite goes in a separate PR (squash merges would lose the file's history).
- **A file does one thing; if it does several, split it.** There is no line limit.
- **`domain` has no storage tags** (`json:`, `gorm:`): a file or table format is its own type in
  the module's `infrastructure/`, mapped to and from the domain type.
- **Unused features are parked** as switched-off skeletons with a `README.md` TODO list; the old
  code is deleted and stays under the git tag `before-parking`
  ([how](docs/architecture/overview.md#parking-a-feature)).

## Running the checks locally

```sh
# Go: build, vet, test (the regression suite, as CI runs it)
scripts/check.sh                                   # whole module
scripts/check.sh ./internal/modules/profiles/...   # vet + test the touched packages (also run the whole suite before "ready")

# Without Go installed: the official image
mkdir -p ~/.cache/garceslab-go
docker run --rm --dns 1.1.1.1 -u "$(id -u):$(id -g)" -e HOME=/tmp \
  -e GOCACHE=/tmp/go/cache -e GOMODCACHE=/tmp/go/mod \
  -v "$PWD:/src" -v "$HOME/.cache/garceslab-go:/tmp/go" -w /src \
  golang:1.27.1 scripts/check.sh

# Web (when seanime-web changed)
cd seanime-web && npm ci && npm test && npm run build

# The WIP rule's own tests (when .github/scripts/pr-ready.sh changed)
bash .github/scripts/pr-ready_test.sh

# The release rules (when .github/workflows/release.yml or release-check.sh changed)
bash .github/scripts/release-check_test.sh

# The modifications index (when modifications/ or MODIFICATIONS.md changed; CI runs --check)
scripts/modifications-index.sh --check

# The docs index and the links (when a doc or a link changed; CI runs both)
scripts/docs-index.sh --check
scripts/links-check.sh
```

Tests in `.github/scripts/known-failing-go-tests.txt` already fail on a clean Seanime v3.10.5
checkout and are skipped (e.g. `TestUsesPrivilegedCommandSettings`). Everything else must pass.
If you fix one of them, remove it from the list in the same PR.

## Screenshots for UI changes

Every UI change needs **BEFORE and AFTER** screenshots in the PR (and in `docs/images/` when they
document a feature).

1. Start a **throwaway local server**, never the maintainer's or any production server:
   ```sh
   docker build -t garceslab-anime-server:dev .
   docker run --rm -d --name ga-scratch -p 127.0.0.1:43299:43211 \
     -e SEANIME_SERVER_HOST=0.0.0.0 -e SEANIME_SERVER_PORT=43211 \
     -e SEANIME_PROFILES_ENFORCE=true garceslab-anime-server:dev
   ```
   Create made-up profiles (Alex, Sam, Kids, …). Don't log in to real accounts (AniList,
   TorBox) on it; anonymous AniList metadata is fine.
2. Capture with headless Chromium, e.g. a one-shot page:
   ```sh
   chromium --headless=new --hide-scrollbars --window-size=1920,1080 \
     --screenshot=after.png http://127.0.0.1:43299/
   ```
   For screens behind clicks ("Who's watching?", settings), drive the page with Playwright or
   the DevTools protocol at a 1920×1080 viewport.
3. Take BEFORE from the base branch and AFTER from yours, with the same data and viewport.
4. For the TV app's screens, follow the TV repository's AGENTS.md (`npm run serve:webos` +
   headless Chromium at 1920×1080).
5. **Privacy check every image** (open it): no real names, IP addresses, server URLs, emails,
   tokens, time zones or paths with user names. Strip metadata and compress:
   `magick in.png -strip -resize '1600x1600>' -quality 78 docs/images/name.webp`.
   `docker rm -f ga-scratch` when done.

## Privacy and safety

- Never commit secrets, `config.toml`, `*.db`, logs, real IPs, hostnames, emails or tokens.
  Use `192.0.2.x` (documentation range) or `<server>` in examples. CI runs gitleaks.
- Debrid links are secrets: never log or print them (the code already avoids it).
- Don't touch production servers, the maintainer's devices or TVs.

## Conventions

- Go: `gofmt`; comments explain why; tests next to the package (`*_test.go`).
- Web: match the surrounding style; user-facing text says "Garceslab Anime", not "Seanime"
  (credits and identifiers stay).
- Commits: [Conventional Commits](https://www.conventionalcommits.org/) (`feat(profiles): …`,
  `fix(debrid): …`, `docs: …`, `test: …`), one topic each. What reaches `main` is the PR
  title (squash merge), so that is the one that must be right.
- Upstream links (Seanime, Seanime Tenji) only in credits and attribution.
