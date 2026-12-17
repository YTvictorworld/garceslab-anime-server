# The library module: watch history, continuity and progress (#217)

Date: 2026-12
Files: `internal/modules/library/**` (was `internal/continuity/*`, `internal/profiles/history/history.go`), `internal/core/{app,config,modules,profiles}.go`, `internal/host/{run,legacy}.go`, `internal/library/playbackmanager/{playback_manager,progress_tracking}.go`, `internal/profiles/importer/importer.go`, the importers of `internal/continuity` (`directstream`, `handlers`, `mediacore`, `mediaplayers/mediaplayer`, `mpvcore`, `plugin`, `videocore`), `codegen/internal/{type_prefixes,generate_plugin_events,generate_hook_events_handlers}.go`, `internal/archtest/legacy_allowlist.txt`

## 2026-12 (refactor step S-17c, #217)

No behaviour change. Seanime's continuity package (the watch history behind "continue watching"
and the resume position) moved into the library module: its types and a `Manager` interface to
`contracts/continuity`, the manager to `application/continuity`. The per-profile history store
of the profiles feature moved to the module's `infrastructure/sqlite`, with its export rows in
`contracts/history`. The playback manager writes an episode's progress through the module's
`Progress` contract. `core.NewApp` builds them with constructors that `internal/host` passes in
`ConfigOptions`. The generated TypeScript types are the same. See
`internal/modules/library/README.md`.
