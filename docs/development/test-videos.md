# Generated test videos
<!-- summary: Small generated test videos for every format the server and the players handle (H.264, Hi10p, HEVC, AC-3, E-AC-3, DTS, TrueHD, FLAC 5.1, ASS, SRT, PGS, no seek index), how to make them, the test that checks them and the web's copy of their headers -->

The browser player's "can this browser play it?" check (#100, see
[Watching in the browser](../features/browser-playback.md)) and the later server-side
repackaging need real files in every format a release can have. They are **generated**: six-second
clips of ffmpeg's test pattern (`testsrc2`) and a 440 Hz tone, so nothing copyrighted is used, and
nothing large is committed.

## Making them

```sh
scripts/fixtures/make-transcode-fixtures.sh            # into test/fixtures/media (git-ignored)
scripts/fixtures/make-transcode-fixtures.sh /tmp/fx    # or any folder
```

It needs ffmpeg with libx264, libx265 and libopus (Debian's and Ubuntu's `ffmpeg` package has them,
with the experimental DTS and TrueHD encoders) and Go. It takes a few seconds.

| File | Video | Audio | Subtitles and other |
|---|---|---|---|
| `h264-aac.mkv` | H.264 High 8-bit, 1280×720 | AAC 2.0 (Japanese) | ASS (English, its font attached), SRT (Spanish) |
| `h264-aac.mp4` | H.264 High 8-bit | AAC 2.0 | index at the start (`faststart`) |
| `h264-dual-audio.mkv` | H.264 High | AAC 2.0 (Japanese, default) + AC-3 5.1 (English) | for audio switching |
| `h264-dts-then-aac.mkv` | H.264 High | DTS 5.1 at 440 Hz (English, default) + AAC 2.0 at 1 kHz (Japanese) | the first track a browser can't play; the tones tell which track a player picked |
| `hi10p-flac51.mkv` | H.264 High 10 (Hi10p) | FLAC 5.1 | |
| `hevc10-opus.mkv` | HEVC Main 10 | Opus 2.0 | |
| `h264-ac3.mkv`, `h264-eac3.mkv`, `h264-dts.mkv`, `h264-truehd.mkv`, `h264-flac51.mkv` | H.264 High | AC-3, E-AC-3, DTS, TrueHD, FLAC, all 5.1 | |
| `h264-aac-pgs.mkv` | H.264 High | AAC 2.0 | two PGS tracks: "Dialogue" (clean white text with a black outline) and "Signs" (two slanted coloured objects at the top) |
| `h264-aac-no-cues.mkv` | H.264 High | AAC 2.0 | **no seek index** (Cues): written to a pipe |
| `h264-aac-sparse-cues.mkv` | H.264 High, 640×360, 45 s | AAC 2.0 | a keyframe (and a cue) only every 20 s |
| `h264-aac-cut.mkv` | | | the first 60 % of `h264-aac.mkv` (a download that stopped) |

Every other file has a keyframe every 2 s.

### Image subtitles (PGS)

ffmpeg can copy PGS into Matroska but can't encode it, so the `.sup` files are written by
`internal/testutil/pgsfixture` (run by the script through `go run
./internal/testutil/pgsfixture/cmd/make-pgs-fixtures`). It draws known sentences with the Go font
(BSD licence, part of `golang.org/x/image`), thresholded to a three-colour palette, and writes the
display sets a player needs (presentation composition, window, palette, objects, end, then an empty
set that clears the screen). The sentences and their times are in `pgsfixture.DialogueLines` and
`SignLines`, so the later recognition of image subtitles (OCR) can be checked against text we know.
Its own tests (`pgs_test.go`) decode the run-length data back and check the segments; they run in
every `go test ./...`.

The ASS track uses the same font, attached to the file as `go-regular.ttf`, and the hand-written
`scripts/fixtures/sample.ass` (a dialogue style and a slanted "sign" style); the SRT track is
`scripts/fixtures/sample.srt`.

## The test that checks them

`internal/modules/playback/infrastructure/matroska/fixtures_test.go` runs the script into a
temporary folder, then checks each file with ffprobe (codec, profile, pixel format, audio codecs and
channels, subtitle codecs, attachments) and with the server's own Matroska parser (the video's codec
id, the seek index, the largest gap between cues). It only runs with `MEDIA_FIXTURES=1` and ffmpeg
installed, so the normal suite stays fast:

```sh
MEDIA_FIXTURES=1 go test ./internal/modules/playback/infrastructure/matroska -run TestGeneratedFixtures -v
```

It also checks the source description the playback decision reads: the video's profile and bit
depth from its codec data match ffprobe's, and the seek index is usable for copying the video
exactly for the files with dense Cues.

`internal/modules/playback/infrastructure/transcoder/cassette/copy_paths_fixtures_test.go` plays the
same files through the server's repackaging paths with real ffmpeg: each one is served by a fake
debrid server, read through the server's loopback source and repackaged into HLS segments that
start on the keyframes the Cues index (which must equal ffprobe's). The video must come out with
the same codec, profile, packets and decoded pictures, each segment starting on a keyframe, and the
audio copied or converted to AAC as the decision says. A 30-second, 50 MB file checks that asking
for the last segment doesn't download the whole file:

```sh
MEDIA_FIXTURES=1 go test ./internal/modules/playback/infrastructure/transcoder/cassette -run TestCopyPaths -v
```

`internal/modules/playback/infrastructure/transcoder/sidechannel/fixtures_test.go` makes its own
60-second file (SRT, ASS and PGS tracks, a cue every 2 s), serves it the same way and checks that
the subtitle side channel of a repackaged stream sends exactly the events the Matroska parser reads
from the file, from the start and after a seek to 50 s (read from a cue's cluster, not from the
start):

```sh
MEDIA_FIXTURES=1 go test ./internal/modules/playback/infrastructure/transcoder/sidechannel -run TestFixture -v
```

`internal/modules/playback/infrastructure/playbacksessions/fixtures_test.go` runs a browser's playback
session end to end: the test videos behind a fake debrid link, the decision for a Chrome-like
profile, the session's playlists and segments (E-AC-3 converted to AAC, the video copied), its
subtitles from the side channel, and the decision log without any link or token:

```sh
MEDIA_FIXTURES=1 go test ./internal/modules/playback/infrastructure/playbacksessions -run TestFixture -v
```

CI's **Media fixtures** job installs ffmpeg and runs all four on every pull request.

## The web's copy of their headers

The browser's check is tested against what the server really sends it for each file: the "watch"
event's Matroska header, exactly as the server's JSON encodes it (the video's codec data included,
since the browser reads the H.264 and HEVC profile from it). The same test keeps that copy in
`seanime-web/src/app/(main)/_features/native-player/__fixtures__/release-headers.json` and fails when
it no longer describes the generated files (codecs, channels, the profile bytes). After changing the
script, rewrite it on purpose:

```sh
MEDIA_FIXTURES=1 go test ./internal/modules/playback/infrastructure/matroska -run TestGeneratedFixtures -update-web-fixtures
```
