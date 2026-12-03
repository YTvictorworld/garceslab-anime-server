# Data races: extension fetch binding (#64)

Date: 2026-12
Files: `internal/util/goja/runtime_lock.go`, `internal/goja/goja_bindings/fetch.go`, `internal/extension_repo/goja_base.go`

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
