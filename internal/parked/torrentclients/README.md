# Torrent clients (parked)

**Parked** in refactor step S-16a (#51, #155): switched off, with only this skeleton and its
table left. Garceslab Anime plays from debrid services and torrent streaming on a home server;
downloading whole torrents to the server with a separate torrent client wasn't used.

## What it did

- **External torrent clients:** Seanime connected to qBittorrent (its Web API, `internal/torrent_clients/qbittorrent`)
  or Transmission (RPC, `internal/torrent_clients/transmission`), picked by
  `settings.torrent.default`. It could start the client's program on the server (custom executable
  path, "open torrent client on start"), logged in, and sent it magnet links.
- **The built-in client** (experimental feature flag `builtinTorrentClient`): an
  anacrolix/torrent client inside the server, with a queue, limits, force start, sequential
  download, trackers, file priorities and rechecks. Its torrents and their state were kept in the
  `local_torrents` table.
- **The repository** (`internal/torrent_clients/torrent_client`) put the three behind one API:
  list torrents (with a category and sort), add magnets, pause, resume, remove, deselect files,
  list a torrent's files, and **smart select** (add a batch torrent with only the files of the
  missing episodes). It also sent the number of active torrents to the web over the WebSocket
  ("show active torrent count").
- It was used by the download page of an anime ("Download" with a torrent from a provider), by
  the auto-downloader (also parked) and by plugins (`ctx.torrentClient`).
- Routes: the six `/api/v1/torrent-client/*` routes (list, details of a built-in torrent,
  actions, files of a torrent, download, add the magnet of an auto-downloader queued item).

## What is left

- `models/`: the `local_torrents` table in seanime.db (`LocalTorrent`), registered by
  `internal/host` so the table and its data stay, migrated as before.
- `contracts/`: the `TorrentClients` interface a new implementation must offer and the route
  types `Torrent` and `TorrentStatus` with the same names and JSON (generated types
  `TorrentClient_Torrent`, `TorrentClient_TorrentStatus`; `Torrent` is also in the plugin types).
  `builtin.go` keeps the built-in client's `TorrentDetails` (answer of `/torrent-client/details`;
  its generated name stays the unresolved `TorrentDetails`, as before).
- `module.go`: the switched-off implementation (`TorrentClients()` returns `ErrParked`) and the
  module `internal/host` lists, which mounts the routes.
- `webapi/torrent_client.go`: the same six routes (web group `API_ENDPOINTS.TORRENT_CLIENT`); each
  answers `501` with
  `{"error": "Torrent clients: this feature is parked in Garceslab Anime", "code": "feature_parked"}`.
- The torrent client settings (`models.TorrentSettings`: default client, qBittorrent and
  Transmission connections, built-in client limits, active torrent count) and the library's
  "open torrent client on start" still load and save, and do nothing. The `builtinTorrentClient`
  feature flag is still read and reported.
- Plugins: `ctx.torrentClient` still has its functions (`getTorrents`, `getActiveTorrents`,
  `addMagnets`, `removeTorrents`, `pauseTorrents`, `resumeTorrents`, `deselectFiles`, `getFiles`);
  each throws "Torrent clients: this feature is parked in Garceslab Anime".
- The web shows the torrent client pages and buttons as "Coming soon". The TV app never called
  these routes.

## TODO to bring it back

Future work: [#138](https://github.com/YTvictorworld/garceslab-anime-server/issues/138) (all parked features: [#145](https://github.com/YTvictorworld/garceslab-anime-server/issues/145)).

1. Decide whether downloading to the server is wanted next to debrid and torrent streaming, and
   which clients (the built-in one alone may be enough on a home server).
2. Make it a module (`internal/modules/torrentclients`) implementing `contracts.TorrentClients`,
   with the clients as adapters in its `infrastructure/`, settings read through the settings
   store passed in, and its own lifecycle (start, stop, the active count job).
3. Own `local_torrents` in its `infrastructure/` (move `models/` there).
4. Keep starting external programs behind the trusted-request checks
   (`internal/handlers/local_security.go`, `isPrivilegedTorrentClient`).
5. Make the routes answer again, give `ctx.torrentClient` back to plugins, enable the web's pages,
   and remove the torrent clients from the parked list in `docs/architecture/overview.md`.

## The old code

Everything is under the git tag
[`before-parking`](https://github.com/YTvictorworld/garceslab-anime-server/tree/before-parking)
(commit `66b79a97`):

- `internal/torrent_clients/torrent_client/`: `repository.go` (the common API, active count),
  `torrent.go` (the `Torrent` type and the conversions), `smart_select.go`, `hook_events.go`
  (empty), tests.
- `internal/torrent_clients/qbittorrent/` (client, `start.go`, and the `application`, `log`,
  `model`, `rss`, `search`, `sync`, `torrent`, `transfer`, `util` packages).
- `internal/torrent_clients/transmission/` (`transmission.go`, `start.go`).
- `internal/torrent_clients/builtin_client/` (`builtin.go`, `classic_storage.go`, tests).
- `internal/handlers/torrent_client.go` (the six handlers, now in `webapi/`),
  `internal/database/db/local_torrent.go` (the `local_torrents` queries), the `LocalTorrent`
  model in `internal/database/models/models.go` (now in `models/`), and the torrent client parts
  of `internal/core/app.go` and `modules.go` (`TorrentClientRepository`, built in
  `InitOrRefreshModules`), `internal/plugin/other.go` and `app_context.go`, and
  `internal/handlers/local_security.go` / `strict_security.go` (`guardPrivilegedTorrentClient`).
- The web: `seanime-web/src/app/(main)/torrent-list/` and `torrent-client/`.
