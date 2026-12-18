# The profiles become a module (#230)

Date: 2026-12
Files: `internal/modules/profiles/**` (was `internal/profiles/*.go`, `internal/profiles/{sessions,settings,profilews,importer,avatars}/*`, `internal/handlers/{profiles,profiles_data,profiles_player,profiles_audit}.go` and the "Now watching" routes of `internal/handlers/profiles_viewers.go`), `internal/modules/library/{module.go,webapi/**}` (was `internal/handlers/profiles_library.go` and the custom lists and activity of `profiles_data.go`), `internal/shared/sqlitex/**`, `internal/profiles/store/store.go`, `internal/core/{app,config,profiles,profiles_ports,tv_updates}.go`, `internal/handlers/{routes,status,profiles_hooks,profiles_viewers}.go`, `internal/host/{run,legacy,module,modules,moduleset}.go`, `codegen/internal/{type_prefixes,generate_handlers}.go`, `internal/archtest/{legacy_allowlist,table_owners}.txt`, `.github/scripts/check-avatars.go`

## 2026-12 (refactor step S-12, #230)

No behaviour change. The profiles feature (the profile manager, PINs and session tokens, the
request middleware, the per-profile settings, the relayed playback lane, the viewer sessions, the
websocket tags, the profile export, the avatars and the profile endpoints) moved into
`internal/modules/profiles`. `internal/host` opens profiles.db through the new
`internal/shared/sqlitex` (only the driver's `_pragma=` options, WAL and the pool; the options are
the same as before), applies its schema (`internal/profiles/store`, until S-20) and passes the
handle to the module and to the library. Legacy code uses the module's `contracts` (the request's
profile lives only in the request context: `FromEcho` is gone); `core` keeps the player glue until
S-15. host passes the module's middleware to the legacy route setup. The per-profile list
endpoints are the library module's `webapi/`; `profiles_data.go` keeps its name in both modules so
the web's endpoint group is the same. The metadata snapshots stay in `internal/profiles/metadata`
(the catalog's) and `profile_autoselect` in the module's settings store (the releases'). The
routes, their answers, the cookie, the websocket events and the generated TypeScript types are the
same; the characterization tests in `internal/handlers` lock them.

The `mobile/` build calls `core.NewApp` without `internal/host` and can't import a module: since
this change it has no profiles (no profiles.db, no profile middleware) and the profile routes
answer 404 there. `mobile/` is planned to be parked; see `internal/modules/profiles/README.md`.
