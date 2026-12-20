# Plugin timers run in the order of their deadlines, and a cancelled timer or replaced debounced call never runs (#303)

Date: 2026-12
Files: `internal/modules/extensions/application/plugin/ui/timers.go`, `internal/modules/extensions/application/plugin/ui/context.go`, `internal/modules/extensions/application/plugin/ui/dx.go`, `docs/development/testing.md`

## 2026-12 (plugin timers under load, #303)

- **`ctx.setTimeout` and `ctx.jobs.debounce`** (`plugin/ui/context.go`, `plugin/ui/dx.go`): Seanime
  gave each timer a goroutine that queued the callback on the plugin's scheduler when it woke up.
  On a loaded machine a 5 ms timer's goroutine could wake up after a 35 ms one set in the same
  turn, so the later callback ran first; and a timer cancelled (or a debounced call replaced by a
  second `debounce`) after its delay had passed, but while the plugin was still busy, ran anyway,
  so a debounced job could run twice. Each `setTimeout` also added a cleanup function that was
  only removed when the plugin stopped. The context now has one timer queue
  (`plugin/ui/timers.go`): a timer's Go timer only asks the scheduler to drain it, the drain runs
  every due timer earliest first (equal deadlines in the order they were set), and a timer leaves
  the queue only right before it runs, so cancelling from the plugin always wins. Stopping the
  context cancels what is left. The queue is a heap ordered by deadline, then by the order the
  timers were set (`container/heap`): a first version scanned every pending timer for each one it
  ran, so 10,000 due timers took over a second on the plugin's thread (review of #307;
  `BenchmarkTimerQueueDrain`). See `docs/development/testing.md` ("Tests that failed only on a
  loaded machine"); tests in `plugin/ui/timers_test.go` and `extensionrepo/goja_plugin_test.go`.
