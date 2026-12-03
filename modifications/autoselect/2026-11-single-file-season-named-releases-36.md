# Debrid auto-select: single-file and season-named releases (#36)

Date: 2026-11
Files: `internal/torrents/autoselect/file_selection.go`, `internal/torrents/analyzer/analyzer.go`, `docs/features/subtitle-autoselect.md`

## 2026-11 (debrid auto-select: single-file and season-named releases, #36)

- **Episode file in a debrid torrent** (`internal/torrents/autoselect/file_selection.go`, new
  `debrid_file_fallback.go`): when the torrent analyzer finds no file for the AniDB episode,
  `selectFileFromDebrid` now tries, in order, the torrent's only video file (as Seanime's P2P
  path already does), the file named with the season/episode the episode metadata gives the
  episode (AniDB 98 → S05E07 for Bleach), and an explicit absolute marker in the name
  (`Episode.98`, `- 098 -`, `(98)`). Each rule picks a file only when exactly one qualifies and
  its name doesn't contradict the episode; one INFO line names the file, episode and rule.
  The debrid file index and path are taken as before.
- **Analyzer** (`internal/torrents/analyzer/analyzer.go`): `newVideoFiles` is exported as
  `NewVideoFiles` (behaviour unchanged) for the auto-select tests. See
  `docs/features/subtitle-autoselect.md`; tests in `autoselect/debrid_file_fallback_test.go`.
