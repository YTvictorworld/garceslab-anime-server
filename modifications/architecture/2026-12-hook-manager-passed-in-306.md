# Plugins get the hook manager passed in instead of reading a global (#306)

Date: 2026-12
Files: `internal/hook/hooks.go`, `internal/hook/helper.go`, `internal/hook/hooktest/`, `internal/modules/extensions/` (`module.go`, `application/extensionrepo/repository.go`, `application/extensionrepo/goja_plugin.go`, `application/plugin/app_context.go`, `application/plugin/anime.go`, `application/plugin/manga.go`, `application/plugin/ui/episode_tab.go`), `internal/core/` (`app.go`, `config.go`, `modules.go`, `profiles.go`, `releases.go`, `anilist.go`), `internal/host/legacy.go`, `internal/catalog/` (`anilist_platform/`, `metadata_provider/`, `fillermanager/`, `anime/schedule.go`, `anilistapi/list.go`), `internal/api/anizip/`, `internal/api/animap/`, `internal/library/entries/`, `internal/manga/`, `internal/handlers/` (`anime.go`, `anime_entries.go`, `anime_collection.go`, `anilist.go`, `manga.go`), `internal/torrents/torrent/`, `internal/torrentstream/`, `internal/modules/playback/` (`module.go`, `application/debridstream/`, `infrastructure/directstream/`), `internal/modules/releases/` (`module.go`, `application/analyzer/`, `application/autoselect/`, `application/matching/`), `internal/modules/library/` (`module.go`, `application/continuity/`, `infrastructure/router/`, `infrastructure/localplatform/`), `docs/`, `AGENTS.md`

## 2026-12 (refactor step S-18b (d), #306)

Nothing changes for people using the app, for extensions or for plugins: the same hooks run in the
same order with the same events, and the plugin types (`hooks_template.ts`, `plugin-events.ts`,
`app.d.ts`) are identical. Golden files recorded on `main` first lock it (which hooks run, their
order and their events, for the library entries, the AniList platform, the per-profile lists, the
torrent search, the matcher and hydrator, the schedule, and what plugins see of a hook).

- **The global goes:** Seanime's `hook.GlobalHookManager` (set by `core.NewApp`, read by about 100
  trigger sites) is removed. The extensions module creates the hook manager
  (`extensions.Module.HookManager`), core keeps it (`core.ExtensionsParts.HookManager`) and passes
  it to every place that triggers a hook: options fields `HookManager` (entries, manga, metadata
  provider, filler manager, torrent and torrent stream repositories, debrid client, direct
  streams, analyzer, auto-select, matcher, hydrator, continuity, per-profile lists), first
  parameters (`GetScheduleItems`, `ListMissedSequels`, `FetchAniZipMedia`, `FetchAnimapMedia`,
  `NewPlatformHelper`), `NewAnilistPlatformWithHooks`, `playback.Deps`, `releases.Deps`,
  `NewContinuity`, `NewProfileLists`, `core.NewProfilesRuntime`. The plugins bind their hooks to
  the plugin app context's manager (`AppContext.HookManager`), which the repository sets to it.
- **What is left:** an unexported fallback manager for code built without one
  (`hook.OrLegacyGlobal`, deprecated `hook.SetGlobalHookManager`/`LegacyGlobal`), which only tests
  reach (mainly `InitTestPlugin`, in a test file another open change edits). The server never
  does: `TestServerCodeAlwaysPassesTheHookManager` reads its source and fails when a manager isn't
  passed. `NewAnilistPlatform` keeps its signature (no manager, for that helper).
- **Unchanged:** the hook lifecycle fixes (#283, #290: unbind under the write lock, trigger copies
  under the read lock, a VM pool per load) and the hooks' order and events.
- **Left for a follow-up:** moving `internal/hook` and `internal/util/goja` (its per-VM lock
  registry is a package variable the `fetch` binding uses) into the module, and removing the
  fallback once `InitTestPlugin` passes its manager.
