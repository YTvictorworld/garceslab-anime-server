# Custom sources stay available during an extension reload (#72)

Date: 2026-12
Files: `internal/customsource/customsource.go`, `internal/extension/bank.go`, `internal/extension/bank_test.go`

## 2026-12 (custom sources during an extension reload, #72)

- **Custom source list swapped at once** (`internal/customsource/customsource.go`): reloading the
  custom sources emptied the manager's lookup maps and then filled them again, so a lookup in
  between missed an installed extension (watch party media ids not translated, saved entries of a
  custom source skipped, custom source media "not found"). A reload now builds a new list and
  swaps it in atomically. Test: `TestManagerLookupsDuringReloadNeverMiss`.
- **Extension bank notifications** (`internal/extension/bank.go`): adding or removing an
  extension notified listeners from a goroutine, so a listener created just afterwards was told
  about a change it had already seen and reloaded for nothing (custom source list emptied, torrent
  search caches dropped); listeners are now notified before `Set`/`Delete` return. Unsubscribing
  closed a subscriber's channels under a different lock than senders hold, so a pending
  notification could panic with "send on closed channel"; and a full buffer blocked every later
  notification to that subscriber for good. Channels are closed under the senders' lock and
  notifications no longer block. Tests in the new `internal/extension/bank_test.go`.
