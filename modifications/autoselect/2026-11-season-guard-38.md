# Auto-select skips files of another season (#38)

Date: 2026-11
Files: `internal/torrents/autoselect/file_selection.go`, `docs/features/subtitle-autoselect.md`

## 2026-11 (auto-select: files of another season for absolutely-numbered episodes, #38)

- **Season guard** (`internal/torrents/autoselect/file_selection.go`,
  `debrid_file_fallback.go`, new `season_guard.go`): the analyzer's file hydrator gives a
  season-named file its in-season number as the AniDB episode, so for an absolutely-numbered
  entry `S05E07` (episode 98) could be selected as episode 7. In the debrid and P2P paths
  (including Seanime's P2P single-file shortcut), a file with an explicit season above 1 whose
  season/episode the episode metadata assigns to another main episode of the entry is now
  skipped, when the entry's episodes span several metadata seasons and the requested episode's
  mapping is complete and unique. One INFO line names the file, episode, expected and found
  season/episode. Per-season entries, files without a season, season-1 files and media without
  metadata behave as before. The analyzer itself is unchanged. See
  `docs/features/subtitle-autoselect.md`; tests in `autoselect/season_guard_test.go`.
