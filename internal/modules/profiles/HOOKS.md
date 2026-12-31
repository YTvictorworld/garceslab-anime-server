# Profiles hooks in upstream files

Garceslab Anime is a hard fork, so these hooks don't have to stay minimal for rebases,
but they document every place where the profiles feature touches Seanime code.
Find them with `grep -rn "profiles-hook" --include=*.go .`

New files (not upstream): `internal/modules/profiles/**` (the module, see its
[README](README.md)), `internal/modules/profiles/infrastructure/store` (profiles.db's schema) and
`internal/profiles/metadata` (the shared metadata snapshots; the table's code is the catalog's), `internal/core/profiles.go`,
`internal/core/profiles_ports.go`, `internal/modules/profiles/webapi/profiles_hooks.go` (was
`internal/handlers/profiles_hooks.go`), `internal/modules/system/webapi/websocket_viewers.go` and
`status_profiles.go` (were in `internal/handlers/profiles_viewers.go` and `profiles_hooks.go`),
`internal/host/profiles_routes_test.go`,
`internal/host/profiles_m2_test.go`,
`internal/modules/library/application/continuity/store.go` (was `internal/continuity`),
`internal/modules/library/webapi/` (the per-profile list routes), `internal/plugin/profiles.go`,
`internal/core/profiles_attribution.go`, `internal/host/profiles_plugin_attribution_test.go`.

## Since refactor step S-19 (b) (the legacy handlers moved into modules)

`internal/handlers` is gone: every file named in the tables below moved into a module with the
same name (see [the overview](../../../docs/architecture/overview.md#the-routes-that-were-the-legacy-handlers)).
The hooks themselves didn't change: the settings, theme, auto-select and websocket hooks are the
`Hooks` type of `webapi/profiles_hooks.go`, built by `profiles.NewHooks` on the module's own
settings store and websocket tags, which the settings, system and releases modules' routes call
through their `ProfileHooks` ports; the profiles block of the status is the system module's
(`status_profiles.go`) and the websocket disconnect grace too (`websocket_viewers.go`). The route
setup that mounts the profiles middleware is `internal/host/routes.go`.

## Since refactor step S-12 (profiles module)

The tables below are the history of each phase; the code moved since then:

| Was | Now |
|---|---|
| `internal/profiles` (service, PINs, tokens) | `internal/modules/profiles/infrastructure/sqlite` (implements the contract's `Service`) |
| `internal/profiles` (`Profile`, errors, `WithProfile`/`FromContext`/`IDFromContext`, attribution) | `internal/modules/profiles/contracts` (imported as `profiles`) |
| `internal/profiles/middleware.go`, `public_routes.go`; `profiles.FromEcho` | `internal/modules/profiles/webapi/middleware.go`; `FromEcho` is gone: `profiles.FromContext(c.Request().Context())` |
| `internal/profiles/lane.go`, `sessions`, `importer`, `avatars` | `internal/modules/profiles/application/` (`lane.go`, `sessions/`, `importer/`, `avatars/`); the session and settings types are in `contracts/sessions` and `contracts/settings` |
| `internal/profiles/settings`, `profilews` | `internal/modules/profiles/infrastructure/settings`, `profilews` |
| `initProfiles` in `internal/core/profiles.go` | `internal/host/legacy.go` `openProfiles` (opens profiles.db through `internal/shared/sqlitex`, builds the module); `core.NewApp` calls it through `ConfigOptions.OpenProfiles` right after creating the websocket event manager |
| `profilesMiddleware()` and `registerProfileRoutes` in `internal/handlers` | `internal/host` passes the module's middleware and routes to `handlers.InitRoutesWithModules` (`ModuleRoutes`); the avatar images are a root route of the module |
| `internal/handlers/profiles.go`, `profiles_data.go` (settings, imports, export), `profiles_player.go`, `profiles_audit.go`, the "Now watching" routes | `internal/modules/profiles/webapi/` (same file names) |
| `internal/handlers/profiles_library.go`, the custom lists and activity of `profiles_data.go` | `internal/modules/library/webapi/` (same file names) |
| the settings, theme, auto-select, websocket and status hooks of `internal/handlers/profiles_data.go` and `profiles.go` | `internal/handlers/profiles_hooks.go` |

## M1: profile manager

| File | Hook |
|---|---|
| `internal/core/app.go` | `App.Profiles` field; `initProfiles(cfg, logger)` right after `db.NewDatabase` (fatal if profiles.db can't be opened or foreign keys are off); `Profiles:` in the `App` literal; cleanup closes the store |
| `internal/core/echo.go` | Static web skipper ignores `/profile-avatars/` (otherwise the HTML5 fallback would answer with `index.html`) |
| `internal/handlers/routes.go` | CORS allows `X-Seanime-Profile`; `profilesMiddleware()` on `/events` (for `?profile=`) and on `/api/v1` right after `OptionalAuthMiddleware`; `registerProfileRoutes(e, v1)` after `/status` |
| `internal/handlers/status.go` | `Status.Profiles` and `Status.CurrentProfile`; `fillProfilesStatus` at the end of `NewStatus` (not on restricted status). From M2 it also replaces `status.user` with the profile (`IsSimulated: true`, never the server's AniList account) and applies the profile's settings and theme |

## M2: local platform, router, per-profile data

The router is installed unless the server runs in offline mode (`profilesPlatformEnabled`).

| File | Hook |
|---|---|
| `internal/core/app.go` | `App.ProfilesRuntime` field; the AniList client is created **without** the server token (it stays in `accounts` for the one-time import); after the platform selection `newProfilesRuntime(...)` builds the anonymous metadata service + `RouterPlatform` and puts the router in `AnilistPlatformRef` |
| `internal/core/anilist.go` | `UpdatePlatform` keeps the router (any other platform is closed); `LoginToAnilist` and `applyRuntimeAnilistClient` return `ErrAnilistLoginDisabled`; `LogoutFromAnilist` is a no-op; `GetUserAnilistToken` returns `""`; `RefreshAnimeCollection()` refreshes the playback lane owner's collection (`refreshAnimeCollectionProfiles`) |
| `internal/core/offline.go` | `SetOfflineMode` refuses to switch while profiles are on |
| `internal/core/modules.go` | `InitOrRefreshAnilistData` ignores the server account (simulated user); the playback modules (playback manager, video core, mpv core, media core, direct stream, torrent stream, debrid, Nakama, playlist) get `a.playbackPlatformRef()` (the `LanePlatform`: calls without a profile in ctx go to the lane owner); playback manager, video core, mpv core, native player and direct stream get `a.playbackWS()` (`ProfileWS` of the lane owner; broadcast when there is no owner); `a.InstallProfilesRuntime()` at the end of `initModulesOnce` (lane activity check, owner's collection pushed to the playback modules on acquire, per-profile watch history, native auto-watching on `PlaybackLoadedEvent`) |
| `internal/modules/library/application/continuity/manager.go`, `history.go` (was `internal/continuity`, refactor step S-17c) | Storage goes through `HistoryStore` (`store.go`; default = the upstream file cache bucket). `*Ctx` variants (`GetWatchHistoryCtx`, `GetWatchHistoryItemCtx`, `UpdateWatchHistoryItemCtx`, `DeleteWatchHistoryItemCtx`, `GetSettingsCtx`); the old methods use the background context = lane owner. `GetSettings()` and the external player paths use the per-profile "watch continuity" switch |
| `internal/database/db_bridge/autoselect_profile.go` | `ProfileAutoSelectHook` (lane owner's auto-select profile during a stream start); `GetGlobalAutoSelectProfile` = the upstream query |
| `internal/plugin/anilist.go`, `anime.go`, `manga.go`, `scanner.go` | Platform calls use `ProfileContext()` (`plugin/profiles.go`) instead of `context.Background()`. Since #26 core sets it to the profile that owns the playback (`ProfilesRuntime.PlaybackProfileContext`: viewer sessions + relayed lane, falling back to the lane owner); list writes and `ctx.anime.getAnimeEntry` use `ProfileContextFor(mediaID)` (the owner of that anime's playback) and log a refusal. See `docs/features/profiles-extensions.md` |
| `internal/core/modules.go` | The plugins' `OnRefreshAnilistAnimeCollection` refreshes `plugin.ProfileContext()`'s profile (`RefreshAnimeCollectionCtx`) |
| `internal/library/entries/missing_episodes.go`, `internal/catalog/anime/schedule.go` | Caches keyed by profile (`Get/Set…CacheFor(profileID)`); `Clear…` clears every profile |
| `internal/handlers/*.go` (anilist, anime_collection, anime_entries, auto_downloader, manga, manga_download, metadata, nakama, playlist, scan, torrent_client) | `h.App.GetAnimeCollection(…)` and friends → `GetAnimeCollectionCtx(c.Request().Context(), …)`, `RefreshAnimeCollection()` → `RefreshAnimeCollectionCtx(…)` (`context.WithoutCancel` in goroutines). Server-wide features (scanner, auto-downloader rule cleanup, Nakama host) use `GlobalAnimeCollection` (union of all profiles) |
| `internal/handlers/anilist.go`, `anime_entries.go` | `anilistStatsCache`, `anilistMissedSequelsCache`, `upcomingEpisodesCache` keyed by profile; stats cleared on refresh |
| `internal/handlers/auth.go` | `HandleLogin` → `410 Gone` |
| `internal/handlers/continuity.go` | Uses the `*Ctx` variants with the request context |
| `internal/handlers/settings.go` | `GET /settings` returns the effective settings; `PATCH /settings` moves the per-profile fields to the profile (`saveProfileSettingsFromBody`); `PATCH /settings/path` routes per-profile paths (`patchProfileSetting`) |
| `internal/handlers/theme.go`, `status.go` (home items) | Theme and home items per profile |
| `internal/handlers/torrent_search.go` | Auto-select profile per profile (falls back to the global one, never to the playing profile's) |
| `internal/handlers/websocket.go` | `tagWebsocketProfile` tags the connection with its `?profile=` profile |
| `internal/handlers/profiles.go` (own file) | Middleware `OnProfile` tags the client id (HTTP requests too), `RejectBusy` = `409 PLAYBACK_BUSY`; delete/logout untag and drop caches; `registerProfileDataRoutes` |

## Phase 4: polish

New files: `internal/profiles/settings/player.go`, `internal/handlers/profiles_player.go`,
`internal/handlers/profiles_audit.go`, `internal/modules/profiles/infrastructure/store/migrations_phase4_test.go`.

| File | Hook |
|---|---|
| `internal/handlers/profiles.go` | `registerProfilePlayerRoutes(v1)` after `registerProfileDataRoutes` |
| `internal/handlers/profiles_data.go` | `afterImport` writes an `import` audit entry; `HandleExportProfile` an `export` entry |
| `internal/modules/profiles/infrastructure/store/migrations.go` | Step 2 rebuilds `profile_audit` (`detail`, no action CHECK) |
| `internal/constants/constants.go`, `internal/updater/announcement.go` | Empty `AnnouncementURL` turns the upstream announcement feed off |

## Phase 3: AniList-like features

New files: `internal/handlers/profiles_library.go`, `internal/host/profiles_p3_test.go`,
`internal/profiles/localplatform/{favourites,editor}.go`, `internal/profiles/importer/anilist_account.go`
(since refactor step S-17d: `internal/modules/library/infrastructure/localplatform` and
`internal/modules/library/infrastructure/importer`; legacy code uses them through
`internal/modules/library/contracts/lists`).
No schema change: favourites, custom lists and activity use the v1 tables.

| File | Hook |
|---|---|
| `internal/handlers/profiles_data.go` | `registerProfileLibraryRoutes(v1)` at the end of `registerProfileDataRoutes`; `HandleImportProfileAnilist` takes `{token}` / `{favourites}` and names token imports in the audit |
| `internal/handlers/profiles_audit.go` | `auditProfileImport` uses the handler's `importAuditSourceKey` when set |
| `seanime-web/.../media-page-header-components.tsx` | `ProfileFavouriteButton` next to the list editor |
| `seanime-web/.../anilist-media-entry-modal.tsx` | With a profile, anime entries save through `PATCH /profiles/me/entries/:mediaId` with `ProfileEntryExtras` (notes, private, custom lists) |
| `seanime-web/.../lists/_containers/anilist-collection-lists.tsx` | Favourites section, "Manage lists", recently watched on the Stats tab |

## Phase 2: viewer sessions (up to three people watching)

New files: `internal/profiles/sessions/**`, `internal/handlers/profiles_viewers.go`,
`internal/host/profiles_viewers_test.go`, `internal/modules/playback/application/debridstream/stream_sessions_test.go`,
`internal/e2e/phase2/**`, `scripts/e2e-phase2.sh`. Design: `docs/features/phase2-direct-play.md`.

| File | Hook |
|---|---|
| `internal/modules/playback/application/debridstream/stream.go` | `StreamManager` holds a relayed `streamSlot` and one direct slot per client (`takeSlot`, `cancelClientStream`, `eventsFor` = `SendEventTo(client)` for direct streams); `notifyDirect` → `DirectStreamObserver` (resolving/ready/failed); `StreamPlaybackType.IsDirect`; the external player link is sent with `noLog` |
| `internal/modules/playback/application/debridstream/repository.go` | `GetStreamURLFor`, `CancelStreamFor`, `CancelDirectStream`, `DirectStreamClientIds`, `SetDirectStreamObserver`, `SetProviderForTesting`; `GetPreviousStreamOptions` locks; auto-select status via `OnStatusCtx` (to the stream's client) |
| `internal/modules/playback/application/debridstream/finder.go` | `db_bridge.FindAutoSelectProfileCtx(ctx, …)` (requesting profile) |
| `internal/modules/releases/application/autoselect/autoselect.go` | `OnStatusCtx`, `WithStatusClient`/`StatusClient`; `updateStatus` takes ctx |
| `internal/database/db_bridge/autoselect_profile.go` | `ProfileAutoSelectCtxHook`, `FindAutoSelectProfileCtx` |
| `internal/profiles/lane.go` | `AcquireFor(p, clientID)` checks the viewing-slot capacity (`SetCapacityFunc`); `ActiveOwner`; debrid start and manual tracking start left `playbackStartRoutes` |
| `internal/profiles/middleware.go` | `acquireLaneIfPlayback` passes the client id |
| `internal/core/profiles.go` | `ProfilesRuntime.Viewers`; the playback module's `InstallViewerSessions` (relayed lane counts as a viewer, capacity check, ended session cancels its debrid resolve, debrid observer, sweep loop; `internal/modules/playback/application/viewersessions` since S-15 (d), called through `PlaybackParts`); `markProfileWatchingOnStart` (shared by the media core and direct sessions); `ProfileAutoSelectCtxHook`; `ViewerSessions()`, `OnDirectSessionPlaying` |
| `internal/modules/playback/webapi/debrid.go`, `application/viewersessions/viewersessions.go` | Start: direct type → viewer session, relayed → lane (`respondPlaybackSlotError`, slot freed on error); cancel: `CancelStreamFor(client)` + session release (moved from `internal/handlers/debrid.go` in S-15 (d)) |
| `internal/modules/playback/webapi/playback_manager.go`, `application/manualtracking/manualtracking.go` | Manual tracking start/cancel and sync-current-progress go through the client's session (`Tracking.Start`, `Cancel`, `Sync`; moved from `internal/handlers` in S-15 (c)); cancel accepts `{mediaId, episodeNumber}` |
| `internal/handlers/websocket.go` | `viewerWebsocketConnected` / `viewerWebsocketDisconnected` (disconnect grace) |
| `internal/handlers/profiles.go` | `registerProfileViewerRoutes(v1)`; `OnProfile` touches the session (idle timeout); delete → `Viewers.ForgetProfile` |
| `seanime-web/.../requests.ts`, `profiles.hooks.ts`, `profiles-settings.tsx` | LANES_FULL with names; `useGetViewerSessions`, `useStopViewerSession`; "Now watching" card |

## Subtitle-aware debrid auto-select

| File | Hook |
|---|---|
| `internal/modules/playback/application/debridstream/track_probe.go` (own file) | `SetTrackPreference` (the `Streams` contract; the package variable `TrackPreferenceCtxHook` until S-15 (b)): the requesting profile's TV player languages (subtitles, audio, ignored labels) |
| `internal/core/profiles.go` | Builds the track preference from `Settings.PlayerPrefs(ctx, profile).TV` and gives it to the debrid client (`SetTrackPreference`) in `InstallProfilesRuntime` |
| `internal/modules/playback/application/debridstream/finder.go`, `stream.go` | `findBestTorrent` passes `autoselect.WithTrackProbe(...)` (preference of the profile in ctx) and an `onProgress` that only reaches the requesting client |

## Viewing preferences per profile (#101)

| File | Hook |
|---|---|
| `internal/core/profiles.go` | `EffectiveDebrid`, `EffectiveTorrentstream` (the debrid and torrent streaming settings with the profile's preferences), `SaveProfileDebridFromBody`, `SaveProfileTorrentstreamFromBody`; `InstallProfilesRuntime` gives the debrid client and the torrent streaming repository the profile's preferred resolution (`SetStreamResolution`) |
| `internal/modules/playback/application/debridstream/track_probe.go`, `finder.go`, `prepare.go` | `SetStreamResolution` (the `Streams` contract): the auto-select and `SelectionKey` use the resolution of the profile in ctx (also "prepare the next episode") |
| `internal/torrentstream/repository.go`, `finder.go` | `SetStreamResolution`: the resolution of the profile the stream is for (the lane owner) |
| `internal/modules/system/webapi/status_profiles.go` | `/status` gives `debridSettings` and `torrentstreamSettings` with the profile's preferences |
| `internal/modules/library/webapi/anime_collection.go`, `anime_entries.go` | the library's streaming entries, default source and availability by the profile's preferences |
| `internal/modules/debrid/webapi/debrid.go`, `internal/modules/playback/webapi/torrentstream.go` | `GET` answers with the profile's preferences; `PATCH` saves them to the profile (none: `403 PROFILE_REQUIRED` if they change) |
| `internal/modules/profiles/webapi/profiles_hooks.go` | `PATCH /settings` and `/settings/path`: a viewing preference without a profile is `403 PROFILE_REQUIRED` |
| `internal/host/subtranslate.go` | automatic translation on/off from the shared player preferences |

## Runtime switches

- `SEANIME_MAX_VIEWERS` (default 3), `SEANIME_VIEWER_IDLE_TIMEOUT` (default `15m`),
  `SEANIME_VIEWER_DISCONNECT_GRACE` (default `45s`): viewer sessions (phase 2).
- `SEANIME_AUTOSELECT_PROBE_TOP` (default 4, max 10, `0` = off): how many cached debrid
  candidates the subtitle-aware auto-select may read the MKV header of.
- `SEANIME_PROFILES_ENFORCE=true`: routes outside `internal/profiles/public_routes.go`
  answer `401 {"error":"PROFILE_REQUIRED"}` without a valid profile token. Still off by
  default until the web (M3) and TV (M4) clients send profiles. With it off, requests
  without a profile see the public catalog, empty lists, and their list writes fail
  with `PROFILE_REQUIRED` (they are never written to some profile).

## Phase 1 playback lane

Since phase 2 this lane is only for **relayed** playback (web player, torrent streams,
library files, transcoding); direct debrid streams use viewer sessions (above), and the
lane counts as one of their slots. Originally: one playback at a time on the whole server. The routes in `profiles.playbackStartRoutes`
take the lane in the middleware; another profile gets `409 PLAYBACK_BUSY` while the
owner's playback is being prepared (90 s grace) or the media core has an active session.
The owner stays after the playback ends, so late progress updates still reach it.
