# Tests that lock what the library lists, progress and continue-watching do today (#211)

Date: 2026-12
Files: `internal/profiles/history/history_characterization_test.go`, `internal/continuity/continuity_characterization_test.go`, `internal/library/playbackmanager/progress_characterization_test.go`, `internal/database/db_bridge/library_characterization_test.go`, `internal/database/db/library_characterization_test.go`, `internal/profiles/localplatform/library_characterization_test.go`, `docs/development/testing.md`, `docs/architecture/coverage-baseline.md`

## 2026-12 (refactor step S-17c prerequisite, #211)

Tests only; no Seanime code changes. Before step S-17c moves the library into the `library`
module, characterization tests lock what it does today, right or wrong, on test databases and
fakes: the per-profile watch history store, the continuity manager, the progress side of the
playback manager, the playlist and local files repositories, the silenced entries and the "auto
update progress" switch, and the per-profile lists. They found the data races #212 (manual
progress tracking) and #213 (local files cache). See `docs/development/testing.md`,
"Characterization tests of the library lists, progress and continue-watching".
