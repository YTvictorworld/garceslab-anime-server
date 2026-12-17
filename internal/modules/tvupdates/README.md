# TV updates module

The server's proxy to an optional, self-hosted TV app updater: `/api/v1/tv-updates/*` (see
`docs/features/tv-updates.md`). Refactor step S-09 (#227) moved it here from `internal/tvupdates`,
`internal/core/tv_updates.go` and `internal/handlers/tv_updates.go`; the routes and their answers
didn't change. The module is flat, because it is small. Why each part exists:

- `module.go`: the wiring that `internal/host` calls. Host reads `SEANIME_TV_UPDATER_URL`,
  `SEANIME_TV_UPDATER_TOKEN` and `SEANIME_TV_UPDATER_TOKEN_FILE` into the module's `Config`
  (`module_config.go`); the module never reads the environment.
- `tvupdates.go`: the service (the settings saved in `<data dir>/tv-updates.json`, the calls to
  the updater, the token kept on the server).
- `contracts/`: the answers (TypeScript prefix `TVUpdates_`, as before), the errors, the
  `Service` the handlers call and the `Playback` port: who may be watching, so an install (which
  closes the TV app) is refused meanwhile. Host passes it from the viewer sessions and the
  playback lane, which are still legacy code (`core.App.TVUpdatesPlayback`).
- `webapi/`: the handlers (same file name as before, so the web's endpoint group doesn't change).
