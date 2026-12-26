# Security module

The request checks of the server (refactor step S-19 (b) moved them here from `internal/handlers`;
what they allow and refuse, their answers and the order of the middleware didn't change):

- `webapi/server_auth_middleware.go`, `webapi/abuse_limits.go`: the server password check on
  `/api/v1` (the `X-Seanime-Token` header or a signed `token` query parameter) and the limit of
  failed logins and websocket upgrades per client address;
- `webapi/server_features_middleware.go`: the features check (the features the
  `--disable-features` flags switched off, `system/contracts/features`);
- `webapi/client_identity.go`, `webapi/middleware.go`: the client id of each request (signed
  header, trusted claimed header or cookie) and its platform, and the CORS rules;
- `webapi/local_security.go`, `webapi/strict_security.go`, `webapi/request_boundary.go`: the
  trusted local origin and host checks, the strict mode boundaries (local only actions, allowed
  folders) and the guards of the settings and actions that run programs on the server's machine;
- `webapi/network.go`: where a request comes from, LAN, tailnet or internet (`RequestNetwork`,
  from the same client address as the access checks: a forwarded header only from a trusted
  proxy). Only the default playback quality reads it (#100: the original at home, Auto away); it
  changes no access rule, the tailnet still counts as home for access;
- `webapi/auth.go`: the AniList login and logout routes (`/auth/login`, `/auth/logout`), which
  answer with the server status of the system module.

`webapi/guards.go` is what the other modules use: each module's webapi declares the checks it
needs in a `Security` interface, and `internal/host` passes the module's `Guards`. The route
setup takes the server-wide middleware from the same value, in this order: the trusted local
boundary, CORS, (logging, recovery,) the client identity, and on `/api/v1` the password check,
(the profiles,) the features check.

The rate limit counters are fields of the handler (before, package variables of
`internal/handlers`), so there is no package-level state; the strict, hardened and lax modes are
still read from `internal/security` (the configuration sets them at startup).
