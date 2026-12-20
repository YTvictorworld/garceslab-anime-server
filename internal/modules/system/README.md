# System module

The server-wide routes that aren't a feature of their own (refactor step S-19 (b) moved them here
from `internal/handlers`; their paths, answers and file names didn't change):

- `webapi/status.go`: the server status (`GET /status`, which the web reads on every page load),
  the home screen items, the logs, the memory statistics and profiles, the announcements;
- `webapi/releases.go` and `webapi/download.go`: the app updates (latest update, changelog,
  install, check), the update downloads and the torrent file download to a folder;
- `webapi/docs.go`: the API docs;
- `webapi/proxy.go`: the video proxy (`/proxy`); `handler.go` also mounts the image proxy
  (`/image-proxy`, `internal/util/proxies`), which the route setup mounted before;
- `webapi/websocket.go` and `webapi/websocket_viewers.go`: the event websocket (`/events`), which
  `internal/host` mounts outside `/api/v1`, and its side of the viewer sessions (a session's
  disconnect grace starts when its client's last websocket closes);
- `contracts/features`: the features the `--disable-features` and `--disable-all-features` flags
  can switch off, their manager and the experimental feature flags (moved from `internal/core`;
  TypeScript prefix `INTERNAL_`, as before).

What the routes need from outside comes in `webapi.Deps`: the legacy app (`App`, an adapter over
`core.App` that `internal/host/legacyapp` builds), the security module's request checks
(`Security`), the profiles module's hooks (`ProfileHooks`) and the handler of the events the
clients send over the websocket. Other modules answer with the status through `Module.Status`,
which host passes them.

The module has no background work, no tables and no package-level state: the caches (client
info, changelog, API docs, newest log name) and the video proxy's clients are fields of the
handler.
