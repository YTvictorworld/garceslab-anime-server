# Discord rich presence is parked (#123)

Date: 2026-12
Files: `internal/parked/discord/`, `internal/discordrpc/` (removed), `internal/handlers/discord.go` (moved), `internal/handlers/routes.go`, `internal/core/app.go`, `internal/core/modules.go`, `internal/core/anilist.go`, `internal/library/playbackmanager/`, `internal/mediacore/mediacore.go`, `internal/mpvcore/mpvcore.go`, `internal/videocore/videocore.go`, `internal/directstream/manager.go`, `internal/plugin/discord.go`, `internal/plugin/app_context.go`, `internal/host/parked.go`, `internal/host/moduleset.go`, `codegen/`, `seanime-web/src/app/(main)/_features/video-core/video-core.tsx`

## 2026-12 (refactor step S-16a, #123)

Garceslab Anime no longer shows what you watch or read as your Discord status. Seanime did it
through the Discord desktop app on the same computer as the server, which a home server never is.

- **Removed** (Seanime code, kept under the git tag `before-parking`): `internal/discordrpc`
  (client, IPC, presence) and every call to it in `core`, the playback manager, media core, mpv
  core, video core and direct stream.
- **`internal/parked/discord`** (the skeleton, see its `README.md`): `contracts/` keeps the
  `Presence` interface, the activity types and the plugin hook events with the same names and
  JSON; `module.go` is the switched-off implementation (`ErrParked`) that `internal/host` lists;
  `webapi/` keeps the five `POST /api/v1/discord/presence/*` routes, which answer `501` with code
  `feature_parked`.
- **Plugins** (`internal/plugin/discord.go`): `$discord.*` still exists and throws "Discord rich
  presence: this feature is parked in Garceslab Anime"; the three Discord hooks stay and never
  fire. The plugin type definitions (`app.d.ts`) keep the same declarations.
- **Web** (`video-core.tsx`): the player no longer asks the server to cancel the Discord activity
  when a stream ends (it would get a 501 and show an error).
- **Settings**: the `discord` section of `models.Settings` is kept, loaded and saved as before.
- **Codegen**: the generated TypeScript types don't change; `endpoint.types.ts` and `app.d.ts`
  only change file-path comments.
