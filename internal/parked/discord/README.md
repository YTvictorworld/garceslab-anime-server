# Discord rich presence (parked)

**Parked** in refactor step S-16a (#51): switched off, with only this skeleton left. Garceslab
Anime runs on a home server, far from the Discord desktop app the feature talks to, so it was never
used.

## What it did

- Showed what the user was watching (anime title, episode, progress bar, cover) or reading (manga
  chapter) as their Discord status, with a button to their AniList profile. It talked to the
  Discord desktop app over its local IPC socket (or named pipe on Windows), so it only worked
  when the server and Discord ran on the same computer.
- The playback code (playback manager, media core, mpv core, video core, direct stream) and the
  web player sent the activity; settings (`models.Settings.Discord`: on/off, anime and manga
  separately, which buttons to show, title or "Seanime" as status) chose what to show.
- Plugins could set an activity (`$discord` in a plugin's UI context) and listen to three hooks
  (`onDiscordPresenceAnimeActivityRequested`, `onDiscordPresenceMangaActivityRequested`,
  `onDiscordPresenceClientClosed`).

## What is left

- `contracts/`: the `Presence` interface a new implementation must offer, the activity types
  and the hook events (same names and JSON, so the generated types `DiscordRPC_*` and the plugin
  type definitions don't change).
- `module.go`: the switched-off implementation (`Presence()` returns `ErrParked`) and the module
  `internal/host` lists, which mounts the routes.
- `webapi/`: the same five routes, `POST /api/v1/discord/presence/{manga,legacy-anime,anime,anime-update,cancel}`;
  each answers `501` with `{"error": "Discord rich presence: this feature is parked in Garceslab Anime", "code": "feature_parked"}`.
- No tables. The `discord` section of the settings stays in `models.Settings` and is still
  loaded and saved as before.
- Plugins: `$discord.*` still exists and throws "Discord rich presence: this feature is parked
  in Garceslab Anime"; the three hooks still exist and never fire.

## TODO to bring it back

Future work: [#132](https://github.com/YTvictorworld/garceslab-anime-server/issues/132) (all parked features: [#145](https://github.com/YTvictorworld/garceslab-anime-server/issues/145)).

1. Decide whether it is worth it: the server and the Discord app must be on the same computer
   (or a small helper on the user's PC that relays the activity).
2. Make it a module (`internal/modules/presence`): `contracts.Presence` here becomes its
   contract; the IPC client goes in `infrastructure/`, the activity rules (what to show,
   throttling, "away" on pause) in `domain/` and `application/`, with tests that don't need
   Discord.
3. Let the playback module declare its own `Presence` port in `application/ports.go` and have
   `internal/host` pass the module's implementation (today it gets nothing).
4. Read the `discord` section of the settings through the settings store passed in
   (`internal/shared/settings`), never from a global.
5. Wire the plugin bindings (`internal/plugin/discord.go`) and fire the three hooks again.
6. Make the routes answer again and remove `Discord` from the parked list in
   `docs/architecture/overview.md`.

## The old code

Everything is under the git tag
[`before-parking`](https://github.com/YTvictorworld/garceslab-anime-server/tree/before-parking)
(commit `66b79a97`):

- `internal/discordrpc/client/` (Discord RPC client: activity, commands, events),
  `internal/discordrpc/ipc/` (the socket or named pipe), `internal/discordrpc/presence/`
  (`presence.go`, the rules; `hook_events.go`, now in `contracts/`; tests).
- `internal/handlers/discord.go` (the five handlers, now in `webapi/`).
- Callers: `internal/core/modules.go` (created and refreshed it, passed it to the players),
  `internal/core/anilist.go` (user name), `internal/core/app.go` (`DiscordPresence` field),
  `internal/library/playbackmanager/progress_tracking.go`, `internal/mediacore/mediacore.go`,
  `internal/mpvcore/mpvcore.go`, `internal/videocore/videocore.go`,
  `internal/directstream/manager.go`, `internal/plugin/discord.go` and
  `internal/plugin/app_context.go`.
- The web: `seanime-web/src/app/(main)/_features/video-core/video-core.tsx` (cancelled the
  activity when a stream ended), `seanime-web/src/app/(main)/manga/_lib/handle-discord-manga-presence.ts`
  and the Discord tab of the settings page.
