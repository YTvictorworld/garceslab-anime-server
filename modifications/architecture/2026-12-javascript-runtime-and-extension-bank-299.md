# The JavaScript runtime moves into the extensions module, the extension bank uses the event bus (#299)

Date: 2026-12
Files: `internal/modules/extensions/application/gojaruntime/` (was `internal/goja/goja_runtime/`), `internal/modules/extensions/application/gojabindings/` (was `internal/goja/goja_bindings/`), `internal/modules/extensions/application/bank/`, `internal/modules/extensions/contracts/bank.go`, `internal/modules/extensions/module.go`, `internal/modules/extensions/application/extensionrepo/`, `internal/modules/extensions/application/plugin/`, `internal/catalog/customsource/customsource.go`, `internal/catalog/metadata_provider/test.go`, `internal/torrents/torrent/repository.go`, `internal/core/app.go`, `internal/core/config.go`, `internal/core/modules.go`, `internal/host/legacy.go`, `internal/host/moduleset.go`, `internal/shared/eventbus/doc.go`, `codegen/`, `docs/`, `AGENTS.md`

## 2026-12 (refactor step S-18b (c), #299)

Nothing changes for people using the app, for extensions or for plugins: the same bindings, the
same `fetch` requests and allowed domains, the same plugin API, hooks and generated TypeScript,
locked by characterization tests recorded on `main` first (the domains `fetch` allows, what its
requests look like with and without the Cloudflare bypass, the cleaned search queries, the
JavaScript names of Go fields, and what the extension bank holds and whom it tells about changes).

- **Moved with `git mv`** (Seanime code): `internal/goja/goja_runtime` (the VM pools) to
  `internal/modules/extensions/application/gojaruntime` and `internal/goja/goja_bindings` (fetch,
  ChromeDP, crypto, the document parser, `FormData`, `AbortController`, the console,
  `$scannerUtils`, the torrent helpers) to `.../application/gojabindings`, package names kept. The
  fixes of #283, #285/#290 (callbacks on the VM's own scheduler or lock, a private pool per load)
  moved unchanged.
- **No package variables:** the two fetch clients were only settings (each request was sent from
  a clone with its own transport and cookie jar), so the client is built per request with the same
  settings; the always-allowed domains and the JavaScript name exception are a function and a
  switch; the two search syntax regular expressions are plain loops (compared with the old
  expressions by a randomized test and a fuzz target).
- **The extension bank is an interface** (`extension.UnifiedBank` in the contracts), implemented
  by the module's `application/bank`, which sends the change notices through the server's event
  bus (`internal/shared/eventbus`, keep-latest subscriptions on three topics) instead of channels of
  its own. Who is told stays the same (the subscribers there are when a change returns, #72); a
  subscriber has one pending notice per kind instead of up to 100, which is all a listener needs
  (it reads the bank again). Subscribers ask only for the notices they read. `core.NewApp` creates
  the server's bus (the bank is built there) and `internal/host` gives the modules that same bus
  and closes it on shutdown; the torrent repository's listener now ends then instead of looping
  on the closed channels. The unused `Lock`, `Unlock` and `Reset` of the bank are gone.
- **Codegen:** exact rows keep the moved packages without a prefix; `types.ts`, `endpoints.ts`,
  `hooks_template.ts`, `plugin-events.ts` and `app.d.ts` don't change.
