# Playing any stream on any device: the playback decision (#375)

Date: 2026-12
Files: `internal/matroska/types.go`, `internal/matroska/parser.go`, `internal/modules/playback/README.md`, `internal/modules/playback/contracts/matroska/metadata.go`, `internal/modules/playback/infrastructure/matroska/mkvparser.go`, `internal/modules/playback/infrastructure/matroska/source.go`, `internal/modules/playback/domain/`

## 2026-12 (playback: describing a file and choosing how it plays on each device, #375)

- **The parser keeps the track each seek index entry points to**
  (`contracts/matroska/metadata.go`, `infrastructure/matroska/mkvparser.go`): Seanime's
  `CueInfo` had only the time and the cluster position; it now also has the cue's track
  (`CueTrack`, not sent to clients; the EBML reader's `Cue.Track` in `internal/matroska` is
  widened from 8 to 64 bits for it), so the server knows whether the Cues index the video densely
  enough to copy it into HLS segments and whether they index a subtitle track. New code next to
  it: `infrastructure/matroska/source.go` maps the parsed header to the new source description
  of `domain/source.go`, with the video's profile and bit depth read from CodecPrivate by
  `domain/codecprivate.go` (issue #100, the plan of PR #371, step 3). Tests in
  `domain/codecprivate_test.go`, `domain/source_test.go`, `infrastructure/matroska/source_test.go`
  and the generated test videos' check (`fixtures_test.go`, `MEDIA_FIXTURES=1`).
- **Choosing per device how a file plays** (new, `domain/clientprofile.go`, `quality.go`,
  `decide.go`, `reasons.go`; the module's `README.md`): the TV's capability preset as a table on
  the server and a browser's declared profile; the quality menu and its encoded tiers (1080p
  6 Mbps, 720p 3 Mbps, 480p 1.2 Mbps, Auto); and the decision ladder direct → remux → audio →
  full, which returns the cheapest path that plays, with reasons in plain words (step 4 of the
  plan). Not wired into the stream start yet: Seanime's behaviour doesn't change. Tests in
  `domain/clientprofile_test.go`, `quality_test.go`, `decide_test.go`.
