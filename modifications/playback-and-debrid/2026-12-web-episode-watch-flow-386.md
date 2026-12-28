# The web player's episode flow follows the TV's rules (#386)

Date: 2026-12
Files: `seanime-web/src/app/(main)/_features/episode-watch/`, `internal/player/types.go`, `internal/modules/playback/infrastructure/videocore/`, `internal/modules/playback/infrastructure/mediacore/mediacore.go`, `internal/modules/playback/application/playlist/manager.go`, `internal/modules/extensions/application/plugin/videocore.go`, `internal/modules/extensions/application/extensionrepo/goja_plugin_types/plugin.d.ts`, `seanime-web/src/app/(main)/onlinestream/_containers/onlinestream-page.tsx`, `seanime-web/src/app/(main)/_features/video-core/video-core-events.ts`, `seanime-web/src/app/(main)/_features/video-core/video-core.tsx`, `seanime-web/src/app/(main)/_features/video-core/video-core-playlist.tsx`, `seanime-web/src/app/(main)/_features/video-core/video-core-settings-menu.tsx`, `seanime-web/src/app/(main)/_features/video-core/video-core.atoms.ts`, `seanime-web/src/app/(main)/_features/media-core/media-core-preferences.ts`, `seanime-web/src/api/hooks/continuity.hooks.ts`, `seanime-web/src/app/(main)/entry/_containers/episode-list/`, `seanime-web/src/app/(main)/entry/_containers/torrent-stream/_components/torrent-stream-episode-section.tsx`, `seanime-web/src/app/(main)/_features/anime-library/_containers/`, `seanime-web/src/app/(main)/_features/profiles/profiles-gate.tsx`, `seanime-web/src/app/(main)/settings/_containers/server-settings.tsx`, `docs/features/web-episode-watching.md`

## 2026-12 (episode resume, watched rules, eye, Skip filler, Up next, #386)

- **Resume each episode from its own position** (`episode-watch/resume-position.ts`,
  `api/hooks/continuity.hooks.ts`, `video-core.tsx`): Seanime's player resumed from the watch
  history, which keeps one position per anime (the last episode opened), and resumed past 90 %
  (its check compared a ratio with 90). The player and the episode card bars now read the
  server's per-episode positions (`/api/v1/continuity/episodes`), with the watch history as the
  fallback, and resume from 10 s to 90 %. Tests in `resume-position.test.ts`.
- **When an episode counts as watched** (`episode-watch/mark-watched.ts`,
  `use-video-core-episode-watch.ts`, `completion-save-queue.ts`, `completion-save.tsx`): Seanime
  sent "completed" at 80 % and left the progress to the server, once, without a retry. Now the
  start of the ending credits or 85 %, whichever comes first, and the web saves the progress
  itself through a queue kept in the browser that retries until the server confirms it (backoff,
  leaving the episode, tab hidden, back online, next page load as the same profile). Tests in
  `mark-watched.test.ts` and `completion-save-queue.test.ts` (including the unmark that must not
  be overtaken by a save in flight).
- **A completion that keeps the progress** (`internal/player/types.go`, `videocore/types.go`,
  `videocore/videocore.go`, `videocore/adapter.go`, `mediacore/mediacore.go`): the player's
  "video-completed" event can carry `keepProgress` (the user unmarked the episode); the media core
  and the global playlist manager then don't update the list progress, while playlists still move
  on; plugins get the flag. Tests `TestCoordinatorKeepsProgressWhenCompletionAsksTo`,
  `TestVideoCompletedCarriesKeepProgress`, `TestPlaylistManagerKeepProgressCompletionAdvancesWithoutProgress`,
  `TestVideoCoreCompletedEventCarriesKeepProgressToPlugins`.
- **The automatic save never moves the progress back** (`completion-save-queue.ts`): checked
  against the list before every send (Seanime's media core had the same guard).
- **The watched eye and "Mark as watched and continue"** (`episode-watched-eye.tsx`,
  `video-core-episode-watch-ui.tsx`, `episode-item.tsx`, `torrent-stream-episode-section.tsx`,
  `video-core-playlist.tsx`): new; an eye on episode rows and in the player's controls, and a
  question when Next is pressed before the end of an unwatched episode.
- **Skip filler and recaps** (`episode-watch/next-episode.ts`, `video-core-playlist.tsx`,
  `video-core-settings-menu.tsx`, `media-core-preferences.ts`): new player setting, saved with the
  profile's web player preferences; "next" also never offers an episode that hasn't aired.
  Tests in `next-episode.test.ts`.
- **Up next card** (`episode-watch/up-next.ts`, `up-next-countdown.ts`, `video-core-up-next.tsx`,
  `video-core.tsx`): Seanime's player jumped to the next episode when the video ended; now a
  card with a countdown comes up at the credits or in the last 90 s, and says when the next
  episode airs for a show still airing. Tests in `up-next.test.ts`.

See [Watching episodes in the web player](../../docs/features/web-episode-watching.md).
