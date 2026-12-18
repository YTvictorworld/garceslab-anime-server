# Nakama, watch together (parked)

**Parked** in refactor step S-16c (b) (#51, PR 3 of the grouped refactor): switched off, with only
this skeleton left. Nobody uses it: the TV app never called its routes (its generated hooks are
unused) and the web only showed it when it was enabled in the settings. It was entangled with the
playlists, torrent streaming and the desktop media players.

## What it did

- **Peers and hosts** (`internal/nakama/`): a server could be a *host* (other Seanime servers
  connect to it over a WebSocket with a password) or a *peer* (it connects to a host). Peers could
  browse the host's shared anime library (its local files and lists) as if it were theirs: the
  library collection, the anime entry pages and the playlist editor merged the host's files
  (`GetHostAnimeLibrary`, `GetHostAnimeLibraryFiles`), and playing one streamed it from the host
  through the server (`/nakama/stream`, `/nakama/host/*/stream`) into the built-in player
  (a `directstream` "nakama" stream that carried the password in its headers).
- **Watch parties**: the host (or a relay room on the Seanime Rooms service) kept the peers'
  players in sync (play, pause, seek, buffering, the episode), with a chat; it worked with local
  files, torrent and debrid streams and online streaming.
- **Status** for the web: `nakama-status` WebSocket events (`Nakama_NakamaStatus`), host connected
  and disconnected events, the sidebar entry and the Nakama modal.
- Routes (`/api/v1/nakama/...`): `ws`, `message`, `reconnect`, `cleanup`, `room/available`,
  `room/create`, `room/disconnect`, `host/anime/library`, `host/anime/library/shared`,
  `host/anime/library/files/:id`, `host/anime/library/files`, `play`, the four stream routes (GET
  and HEAD), `host/debridstream/url`, and `watch-party/create`, `join`, `leave`, `chat`.

## What is left

- `contracts/`: the `Nakama` interface (connect to a host, the host's library, watch parties, the
  status) and the types the web and the TV compile against (`Nakama_NakamaStatus`,
  `Nakama_MessageResponse`, `Nakama_NakamaAnimeLibrary`, `Nakama_NakamaLocalFiles`, the watch party
  session types...), with the same TypeScript names.
- `module.go`: the switched-off implementation (`Nakama()` returns `ErrParked`) and the module
  `internal/host` lists, which mounts the routes.
- `webapi/nakama.go`: the 25 routes (web group `API_ENDPOINTS.NAKAMA`); each answers `501` with
  `{"error": "Nakama: this feature is parked in Garceslab Anime", "code": "feature_parked"}`
  (a HEAD answer has no body).
- **Settings still work:** `models.Settings.Nakama` (`NakamaSettings`) loads and saves as before;
  nothing reads it. The server auth middleware no longer has a Nakama host-password branch and the
  profiles middleware no longer treats the Nakama paths as public: a Nakama request needs the server
  password like any other (the old branch reset the failed-login counter, see the test
  `TestParkedNakamaPathsDontBypassTheFailedLoginLimit`). Bring both back with Nakama.
- **Types that mention Nakama stay**, never filled: `Anime_NakamaEntryLibraryData` and
  `nakamaLibraryData` of library entries, `_isNakamaEpisode`, `isNakamaEntry`, the playlist watch
  type `nakama`, `player.PlaybackTypeNakama`, the `nakama` WebSocket client event type. The TV app
  uses some of these types, so their names stay.
- A playlist episode saved from a host's library (`isNakama`) stops the playlist with the parked
  error.
- The web: the Nakama settings tab is disabled ("Coming soon"); the sidebar entry (shown only when
  Nakama is enabled in the settings) is disabled; the Nakama manager and the watch party chat are
  no longer mounted, so the web never calls the parked routes.
- No tables.

## TODO to bring it back

Future work: [#142](https://github.com/YTvictorworld/garceslab-anime-server/issues/142) (TV:
YTvictorworld/garceslab-anime-tv#107; all parked features:
[#145](https://github.com/YTvictorworld/garceslab-anime-server/issues/145)).

1. Decide what "watch together" should be for this project (the owner's idea in #142): between
   profiles of the same server, between servers, or both.
2. Make it a module (`internal/modules/watchparty` or similar) that uses `playback` through its
   contracts (the video core's events and commands), instead of reaching into `directstream`,
   torrent streaming and the debrid client.
3. If sharing a library between servers comes back, keep the host's files out of the library
   handlers: a port of the library module, not branches in `anime_collection.go`,
   `anime_entries.go` and `playlist.go`.
4. Bring back the stream proxy with tests (Range requests, the password header, the HMAC token),
   and the watch party sync with a fake player and a fake clock.
5. Make the routes answer again, mount the web's Nakama manager, enable the settings tab and the
   sidebar entry, and remove Nakama from the parked list in `docs/architecture/overview.md`.

## The old code

Everything is under the git tag
[`before-parking`](https://github.com/YTvictorworld/garceslab-anime-server/tree/before-parking)
(commit `66b79a97`; the latest version is in the commit before this pull request):

- `internal/nakama/` (`nakama.go`, `connect.go`, `host.go`, `peer.go`, `handlers.go`, `room.go`,
  `share.go`, `watch_party*.go` and their tests).
- `internal/handlers/nakama.go` and its routes in `internal/handlers/routes.go`.
- `internal/directstream/nakama.go` (the "nakama" stream; its header tests now use a URL stream).
- The wiring in `internal/core/modules.go` (`NakamaManager`, its settings) and
  `internal/core/app.go` (field and cleanup).
- The Nakama branches of `internal/handlers/anime_collection.go`, `anime_entries.go`,
  `playlist.go` and `internal/playlist/manager.go`.
- The web (still in the tree, not mounted or disabled):
  `seanime-web/src/app/(main)/_features/nakama/`, `settings/_containers/nakama-settings.tsx`,
  `_features/video-core/video-core-watch-party-chat.tsx`, `api/hooks/nakama.hooks.ts`.
