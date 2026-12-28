# Web seasons row, per-profile time zone, Upcoming like the TV, tag in the player, refresh on reconnect (#388)

Date: 2026-12
Files: `internal/modules/profiles/contracts/settings/player.go`, `seanime-web/src/lib/seasons/`, `seanime-web/src/lib/time-zone/`, `seanime-web/src/lib/upcoming/`, `seanime-web/src/lib/server/reconnect-resync.ts`, `seanime-web/src/lib/server/use-resync-on-reconnect.ts`, `seanime-web/src/app/(main)/entry/`, `seanime-web/src/app/(main)/schedule/`, `seanime-web/src/app/(main)/discover/_containers/discover-airing-schedule.tsx`, `seanime-web/src/app/(main)/settings/page.tsx`, `seanime-web/src/app/(main)/_features/profiles/`, `seanime-web/src/app/(main)/_features/media-core/media-core-playback-info.tsx`, `seanime-web/src/app/(main)/_features/video-core/video-core-top-section.tsx`, `seanime-web/src/app/(main)/_features/mpv-core/mpv-core-top-section.tsx`, `seanime-web/src/app/websocket-provider.tsx`, `docs/features/web-seasons-and-time-zone.md`

## 2026-12 (TV features on the web, #388)

- **Seasons row** (`seanime-web/src/app/(main)/entry/_components/seasons-row.tsx`): Seanime's
  anime page only had Relations and Recommendations. It now also shows the whole franchise in
  order (seasons, movies, OVAs, specials) with the profile's progress, built from AniList
  relations with the TV's rules (`seanime-web/src/lib/seasons/franchise.ts`, tests in
  `franchise.test.ts`).
- **Time zone setting**: Seanime showed airing times and Schedule days in the browser's zone.
  The profile can now choose a zone (Settings → User Interface, and the Schedule's options); it
  is saved as `web.timeZone` in the profile's player preferences (the server accepts and checks
  it, `player.go`; test `TestPlayerPrefsWebTimeZone`) and used by the Schedule, the airing
  schedule, the anime page's next episode and the Upcoming cards. Tests in `time-zone.test.ts`.
- **Upcoming episodes**: only airing shows on the Watching list the profile is caught up on, with
  a live countdown (`seanime-web/src/lib/upcoming/upcoming-episodes.ts`, tests next to it).
- **Episode tag in the player**: the top bar of the web player (and the mpv player) shows the
  CANON / FILLER / RECAP / MIX pill.
- **Refresh after a reconnect** (`seanime-web/src/lib/server/use-resync-on-reconnect.ts`): the
  lists, progress and open page are read again when the live connection comes back, at most
  once per 15 s (`reconnect-resync.ts`, tests in `reconnect-resync.test.ts`).

See [the doc](../../docs/features/web-seasons-and-time-zone.md).
