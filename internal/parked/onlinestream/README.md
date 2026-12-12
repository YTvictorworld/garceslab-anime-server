# Online streaming (parked)

**Parked** in refactor step S-16a (#51): switched off, with only this skeleton and its table left.
Garceslab Anime streams through debrid; playing episodes from streaming websites wasn't used.

## What it did

- An online streaming provider extension found the anime on a streaming website. The server listed
  its episodes (with filler tags from the filler manager), returned the video sources and subtitles
  of one episode, and the web or the TV played them through the server's proxy.
- A manual match (`onlinestream_mappings` table) fixed a wrong match between an AniList anime and
  the anime on a provider; episode lists and sources were cached.
- Routes: `POST /api/v1/onlinestream/episode-list`, `/episode-source`, `/search`,
  `/manual-mapping`, `/get-mapping`, `/remove-mapping`, and `DELETE /api/v1/onlinestream/cache`.
- Plugins: `$fillerManager.hydrateOnlinestreamFillerData` and the hook
  `onHydrateOnlinestreamFillerDataRequested`.

## What is left

- `models/`: `OnlinestreamMapping` (table `onlinestream_mappings` in `seanime.db`), registered by
  `internal/host` with the app database, so the table and its data stay.
- `contracts/`: the `OnlineStreaming` interface a new implementation must offer, the route types
  (`Episode`, `EpisodeSource`, `VideoSource`, `EpisodeListResponse`, `Subtitle`,
  `MappingResponse`) and the hook event, with the same names and JSON, so the generated types
  `Onlinestream_*` and the plugin type definitions don't change.
- `module.go`: the switched-off implementation (`OnlineStreaming()` returns `ErrParked`) and the
  module `internal/host` lists, which mounts the routes.
- `webapi/onlinestream.go`: the same seven routes. Five answer `501` with
  `{"error": "Online streaming: this feature is parked in Garceslab Anime", "code": "feature_parked"}`.
  **Two answer an empty result** (owner's decision): `episode-list` (`{"episodes": [], "media": null}`)
  and `get-mapping` (`{"animeId": null}`), because the TV app's "Online" tab calls them by itself
  when it opens, if online streaming is turned on in the settings. That keeps a server with the
  setting on free of error messages until a TV change hides the tab.
- The settings (`library.enableOnlinestream`, the default episode source) still load and save.
  The web shows the Online streaming tab of the settings and of the anime page as "Coming soon".
- Plugins: `$fillerManager.hydrateOnlinestreamFillerData` still exists and throws; the hook still
  exists and never fires.

## TODO to bring it back

Future work: [#136](https://github.com/YTvictorworld/garceslab-anime-server/issues/136) (all parked features: [#145](https://github.com/YTvictorworld/garceslab-anime-server/issues/145)).

1. Decide whether it is worth it next to debrid streaming (sources from websites are less reliable
   and need their own extensions).
2. Make it a module (or part of `playback`): `contracts.OnlineStreaming` here becomes its contract;
   providers stay extensions (asked through the extensions module's contracts); matching,
   caching and the manual mapping table move to its `infrastructure/` (move `models/` there).
3. Ask the catalog module for the anime and its episodes and the filler data, through their
   contracts, instead of `core.App`.
4. Make the routes answer again, bring back the filler hook and the plugin function, enable the
   web's tabs, and remove online streaming from the parked list in `docs/architecture/overview.md`.
   Coordinate with the TV app, whose Online tab still exists.

## The old code

Everything is under the git tag
[`before-parking`](https://github.com/YTvictorworld/garceslab-anime-server/tree/before-parking)
(commit `66b79a97`):

- `internal/onlinestream/`: `repository.go` (the types, now in `contracts/`, and the episode list
  and sources), `repository_actions.go`, `manual_mapping.go`, `providers/common.go`, tests.
- `internal/handlers/onlinestream.go` (the seven handlers, now in `webapi/`),
  `internal/database/db/onlinestream.go` (the mapping table's helpers),
  `internal/database/models/models.go` (`OnlinestreamMapping`, now in `models/`).
- `internal/library/fillermanager/fillermanager.go` (`HydrateOnlinestreamFillerData`) and
  `hook_events.go` (the event, now in `contracts/`), `internal/plugin/other.go`,
  `internal/plugin/app_context.go`, `internal/core/app.go`.
- The web: `seanime-web/src/app/(main)/onlinestream/` and the anime entry page's online streaming
  view. The TV app: `src/components/features/onlinestream/` and the anime entry "Online" tab.
