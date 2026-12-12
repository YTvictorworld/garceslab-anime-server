# Data races: plugin callbacks and hooks on the same runtime (#154)

Date: 2026-12
Files: `internal/util/goja/runtime_queue.go`, `internal/util/goja/async.go`, `internal/util/goja/scheduler.go`, `internal/goja/goja_runtime/goja_runtime_manager.go`, `internal/goja/goja_bindings/fetch.go`, `internal/goja/goja_bindings/chromedp.go`, `internal/extension_repo/goja_plugin.go`, `internal/extension_repo/goja_base.go`, `internal/plugin/store.go`, `internal/plugin/storage.go`, `internal/plugin/anilist.go`, `internal/plugin/system.go`, `internal/plugin/app_context.go`, `docs/development/testing.md`

## 2026-12 (data races: one owner per plugin runtime, #154)

- **Hook runtimes have one owner** (`goja_runtime_manager.go` `Manager.Run`): Seanime ran plugin
  hooks on runtimes from a pool, but bound `$store`, `$storage`, the custom AniList client and
  `$osExtra.asyncCmd` on those runtimes with the plugin's UI scheduler. Their callbacks then ran
  on a pool runtime from the scheduler goroutine while a hook was still using it: data races
  that corrupted the script's state and could crash the server (nil pointer inside goja). A hook
  now holds the runtime's `gojautil.RuntimeLock` while it runs, and skips pooled runtimes whose
  lock is taken instead of waiting for them.
- **Callbacks go to the runtime that registered them** (new `runtime_queue.go` `RuntimeQueue`,
  `AsyncScheduler`; `goja_plugin.go` `BindPluginAPIs`): each pool runtime gets its own queue that
  runs its callbacks in order while holding its lock; the UI runtime keeps its scheduler. Errors
  still reach the plugin's exception handler. `$await` on a pool runtime
  (`async.go` `BindAwaitLocked`) releases the lock while it waits, so a hook can still
  `$await(fetch(...))`.
- **Same cause elsewhere**: extension providers bound `$store.watch` with their scheduler while
  `callClassMethod` used the runtime under its lock (`goja_base.go`, now a `RuntimeQueue`); the
  UI runtime's global `fetch` settled promises under `RuntimeLock` instead of on its scheduler
  (`fetch.go` `BindFetchScheduled`); ChromeDP without a scheduler ran callbacks with no lock at
  all (`chromedp.go`, now under `RuntimeLock`; the UI runtime binds it with its scheduler).
- Tests: `extension_repo/goja_plugin_pool_owner_test.go`, `goja_runtime/goja_runtime_manager_test.go`,
  `util/goja/runtime_queue_test.go`, `goja_bindings/chromedp_owner_test.go`. See
  `../../docs/development/testing.md`.
