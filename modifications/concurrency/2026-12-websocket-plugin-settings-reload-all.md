# Live updates, plugin settings and "reload all" extensions (#275, #292, #276, #291)

Date: 2026-12
Files: `internal/events/websocket.go`, `internal/handlers/websocket.go`, `internal/modules/extensions/application/extensionrepo/external_plugin.go`, `internal/modules/extensions/application/extensionrepo/repository.go`, `internal/modules/extensions/webapi/handler.go`, `internal/modules/extensions/webapi/extensions.go`

## 2026-12 (websocket sends, #275)

- **One stuck client no longer delays everyone** (`internal/events/websocket.go`): Seanime wrote
  every event to every connection while holding the manager lock and without a write deadline.
  A client that stopped reading (a sleeping TV, a dead network link) blocked every event and
  every connect and disconnect once its socket buffers were full. Each connection now has its
  own queue (1024 events) and writer goroutine, with a 10 s write deadline; the lock is only held
  to queue. A connection whose queue is full or whose write times out is removed and its
  websocket closed (the device reconnects). Events keep their order per connection, the writer
  ends when the connection is removed, and an event that can't be encoded (NaN) is skipped
  instead of sending an empty message. Tests: `TestStuckClientDoesNotDelayOthers`,
  `TestConnectionsLeaveNoWriterBehind` in `websocket_send_test.go`.

## 2026-12 (event right after connecting, #292)

- **An event sent right after a device connects reaches it** (`internal/handlers/websocket.go`):
  the `/events` handler added the connection to the manager after the upgrade answer had
  reached the client, so an event sent in between (the settings event of `POST /start` right
  after the client connected) was lost. The handler now registers the connection, with its client
  identity event queued first, before the upgrade; events wait in its queue until the websocket
  is open. The profile tag is set before too. Tests: `TestEventSentRightAfterConnectIsNotLost`
  in `websocket_register_test.go`, `TestRegisteredConnKeepsEarlyEventsInOrder` in
  `internal/events/websocket_send_test.go`.

## 2026-12 (plugin settings, #276)

- **Two plugin settings changes at once keep both** (`internal/modules/extensions/application/extensionrepo/external_plugin.go`):
  granting a plugin's permissions, pinning trays and removing a plugin each read the settings,
  changed them and saved them without a lock, so two at the same time lost one. They now go
  through `updatePluginSettings`, which reads, changes and saves under one lock (the settings
  are one record for all plugins); `GetPluginSettings` takes the same lock. Test:
  `TestConcurrentGrantAndPinKeepBothChanges` in `plugin_settings_concurrent_test.go`.

## 2026-12 ("reload all" extensions, #291)

- **"Reload all" extensions works over HTTP** (`internal/modules/extensions/webapi/handler.go`,
  `extensions.go`): Seanime registered `POST /api/v1/extensions/external/reload` twice, for
  "reload all" and for "reload one", and only the second answered, so the web's "reload all" (no
  body) reloaded an extension with an empty id and nothing changed. The route is registered once;
  without an id it reloads every extension, with an id only that one. The web endpoint names and
  the path are unchanged. Tests: `TestReloadAllExtensionsOverHTTP` and
  `TestWebReloadEndpointsShareOnePath` in `internal/host/extensions_reload_all_test.go`.

## 2026-12 (review of #294: extension loads one at a time)

- **"Reload all", startup's load and single reloads no longer overlap** (`internal/modules/extensions/application/extensionrepo/external.go`, `repository.go`):
  with "reload all" reachable over HTTP, two of them, or one during startup's load, could
  interleave their unloads and loads, and one ran with startup's narrowed types (it dropped the
  extensions of the other types). Every load now holds `loadMu`, and the loads that must see every
  type (`ReloadAllExternalExtensions`, single reloads) first wait for a running `LoadOnlyWrapper`
  (`loadOnlyMu`). A new load that replaces a running one of the same extension stops it
  (`setGojaExtension`); `Set` overwrote it and left it running with its hooks. Tests:
  `TestExtensionLoadsDoNotOverlap`, `TestReloadAllWaitsForStartupLoad`,
  `TestReplacedExtensionLoadIsStopped` in `external_reload_concurrent_test.go`.

## 2026-12 (review of #294: an empty id is not "reload all")

- **A single reload with an empty id is refused** (`internal/modules/extensions/webapi/extensions.go`):
  the dispatch of #291 treated an empty id as "reload all", which would stop every plugin and
  provider in use (on the TV too). Now only a request without a body or without an `id` field
  reloads everything; an empty (or blank) id, or a body that isn't JSON, answers 400. Tests: `TestReloadAllExtensionsOverHTTP`
  in `internal/host/extensions_reload_all_test.go`.

## 2026-12 (review of #294: viewer session when an upgrade fails)

- **A failed websocket upgrade still releases the viewer session** (`internal/handlers/websocket.go`):
  the connection is registered before its upgrade (#292), so its id counts as open meanwhile.
  When another connection of the same device closed then, its disconnect left the viewer session
  to the new one, and if the new upgrade failed nobody released it. The failure path now runs the
  same disconnect check. Pending connections still count in the client list, so per-profile
  events sent in that window are not lost. Test: `TestFailedUpgradeStartsTheViewerDisconnectGrace`
  in `internal/handlers/websocket_register_test.go`.
