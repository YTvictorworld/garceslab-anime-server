# Tests that lock what the debrid providers do today (#202)

Date: 2026-12
Files: `internal/debrid/torbox/requests_test.go`, `internal/debrid/realdebrid/torrents_test.go`, `internal/debrid/alldebrid/alldebrid_test.go`, `internal/debrid/premiumize/premiumize_test.go`, `internal/debrid/debrid/debrid_test.go`, `internal/debrid/client/providers_test.go`, `internal/database/db/debrid_settings_characterization_test.go`, `docs/development/testing.md`, `docs/architecture/coverage-baseline.md`

## 2026-12 (refactor step S-13 prerequisite, #202)

Tests only; no Seanime code changes. Before step S-13 moves the debrid provider contract and
the provider adapters into the `debrid` module, characterization tests lock what they do today,
right or wrong, against fake HTTP servers (no real debrid service, no real key): how the TorBox,
Real-Debrid, AllDebrid and Premiumize adapters build their requests and map the answers, which
adapter the debrid client builds for each provider name, Premiumize's transfer hashes in the app
database, and the debrid and dummy debrid settings caches. They found the data race #201 in those
caches. See `docs/development/testing.md`, "Characterization tests of the debrid providers".
