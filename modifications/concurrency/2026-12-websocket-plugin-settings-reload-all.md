# Live updates, plugin settings and "reload all" extensions (#275, #292, #276, #291)

Date: 2026-12
Files: `internal/events/websocket.go`, `internal/handlers/websocket.go`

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
