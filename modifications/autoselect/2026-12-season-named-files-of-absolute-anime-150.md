# A release named by season and episode works for an anime numbered absolutely (#150)

Date: 2026-12
Files: `internal/modules/releases/domain/season_episode.go`, `internal/modules/releases/application/matching/hydrator.go`, `internal/modules/playback/application/debridstream/finder.go`, `docs/features/subtitle-autoselect.md`

## 2026-12 (season/episode names of absolutely-numbered anime, #150)

- **The release's files are mapped to the absolute episode** (`absoluteEpisodeFromSeason`,
  `internal/modules/releases/application/matching/hydrator.go`; rule `AbsoluteEpisodeAt` in the
  new `internal/modules/releases/domain/season_episode.go`): with a forced media (every analysis
  of a release's files), Seanime's file hydrator gave a file its parsed episode whatever its
  season, so `One.Piece.S04E07…` was AniDB episode 7 and picking it for ONE PIECE episode 54
  failed with "could not find episode 54 in torrent", with or without "Auto-select file". Now a
  file named with a season of 2 or more gets the AniDB episode the episode metadata places at
  that season/episode, when the entry's main episodes span two or more seasons and exactly one
  sits there. Per-season entries, season-1 and absolute names, and files without a season are
  read as before (only files with a later season read the metadata). Table test
  `TestAbsoluteEpisodeAt` (`domain/season_episode_test.go`); regression tests
  `TestAnalyzeSeasonEpisodeNamesOfAnAbsolutelyNumberedEntry` and
  `TestAnalyzeSeasonEpisodeBatchOfAnAbsolutelyNumberedEntry`
  (`application/analyzer/season_episode_test.go`) and
  `TestChooseManualFileSeasonEpisodeOfAbsolutelyNumberedAnime`
  (`debridstream/season_episode_file_test.go`) fail before the fix and pass after;
  `TestAnalyzeSeasonEpisodeUnchangedCases` locks the unchanged cases.
- **A clear message when the files can't be mapped** (`episodeNotFoundError`,
  `internal/modules/playback/application/debridstream/finder.go`): when a release picked by hand
  has no file for the episode and its video files are named by season (2 or more), the error says
  so and suggests another release instead of a bare "could not find episode N in torrent".
  See `docs/features/subtitle-autoselect.md` ("Finding the episode file").
