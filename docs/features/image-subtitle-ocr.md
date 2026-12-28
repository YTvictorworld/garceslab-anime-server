# Image subtitles to text (OCR)
<!-- summary: A release whose wanted subtitles are only images (PGS) gets a text track read by Tesseract on the server, once per file: "English (OCR, automatic)" in the players, and a source for the translation; signs skipped, low-confidence lines dropped, one thread at low priority, waits when the CPU is hot -->

Blu-ray releases often have only image subtitles (PGS). The TV can't draw them, and the
translation needs text. Since #100 step 15 the server reads their text with **Tesseract 5**, on
its own CPU, nothing sent outside, **once per file**: the players get an extra text track named
"English (OCR, automatic)" (or French, Spanish), and the translation can use it like any English
or French text track.

## When it runs

- **At a stream start** (debrid, every player): the server reads the file's header in the
  background; when the subtitle track the profile wants is an image track and no text track is in
  a preferred or translatable language (English, French), the image track in the preferred
  language (else the first translatable one) is recognised. Only English, French and Spanish
  image tracks: the image has those three languages' data.
- **On demand** for a track of a browser's playback session: `POST /api/v1/playback/ocr`
  `{sessionId, track}` (the session must be the caller's, the track an image track of its own
  file; one running OCR per session, at most 5 requests a minute per client, more get `429` with
  `retryable`).
- A file already recognised is never recognised again, and its header isn't read again; nor is the
  header of a file whose header showed no OCR is needed (remembered in memory).
- A track that **fails** keeps what it recognised and waits before another try: 1 h, then 6 h,
  then 24 h; after 4 failures in a row it is given up (the on-demand route answers `409
  OCR_RETRY_LATER` meanwhile). A track cut short by a server stop or crash is marked failed at the
  next start and tried again (it doesn't count as a failure), and half-written files are removed.
- **A read cut short is a failure** (test-server run): the reader keeps track of how far it got,
  and a read that ends more than 5% (at most 4 MiB) before the file's size is
  `ErrReadEndedEarly`; a run that read no display set at all is `ErrNothingRead` (two such runs in a
  row, both reading the whole file, give the track up: it has no images). Both wait for
  the next try like any failure, so a track is never stored "ready" with nothing in it (one
  stored that way before is run again). A ready track with no line kept isn't announced to the
  translation nor listed for it. A translation job whose OCR source has no lines yet (not recognised, or an
  empty track being run again) ends at once ("the image subtitles aren't recognised yet"),
  without retries; the track's ready event starts a new job once it has lines.
- Only image tracks numbered 1 to 64 (the demuxer selects tracks with a 64-bit mask); others are
  never picked (`400 OCR_TRACK` on demand).

## How it works

1. **Read** the image track's display sets with the Matroska demuxer, starting at the cluster
   where the viewer is, then the part before (a background read paced at 6 MB/s, through its own
   ranged reader of the link). The cluster is found by its ID followed by a valid size and its
   Timestamp element; a false match is skipped for the next one, and after 8 the track is read
   from the file's start.
2. **Decode** with the hardened `internal/pgs` decoder (caps on sizes and objects, fuzzed).
3. **Skip signs**: a display set with several objects, entirely in the upper half of the screen,
   or with text that isn't white/grey or yellow is skipped; recognising decorated, rotated or
   coloured text gives wrong lines.
4. **Prepare** each bitmap: crop to the text, black text on white (text and outline told apart by
   brightness, so red or blue text works too), ×2, with a white margin. Bitmaps over 1920×1080 are
   refused before anything is allocated. Identical bitmaps are recognised once.
5. **Recognise** with `tesseract stdin stdout -l <lang> --psm 6 tsv`: one process at a time, one
   thread (`OMP_THREAD_LIMIT=1`), `nice 10`, 10 s per image, output capped at 1 MB.
6. **Keep** the lines whose words' mean confidence is 60 or more; drop the rest rather than show
   them wrong. Write an SRT (a line from the upper part of the screen gets the `{\an8}` position
   tag; blank lines inside a line are collapsed and a recognised `-->` becomes `->`, so text can't
   make fake cues), sorted by time, saved every 5 s while it works so the first lines are there
   within seconds. A track keeps at most 10,000 lines and 2 MB of text.
7. **Store** the track: a row in seanime.db's `ocr_tracks` (owner `playback`, version 3) and the
   SRT in `<data>/playback-ocr/`, keyed by the file (provider, release hash, file id) and the track
   number. The folder is capped at 256 MB: past it the least recently read finished tracks go.

**Heat:** the worker waits while the shared thermometer's CPU median is at 90 °C or more, and
resumes at 85 °C (translation pauses earlier, at 82 °C; video conversion at 85 °C).

The log has one line per track: kept, dropped and skipped lines, and the time it took.

## Who uses it

- **Browser:** a ready OCR track is added to the player's subtitles as a text track (and selected,
  since it was made because the wanted subtitles were only images). The original PGS track stays
  available (the browser draws it too). A playback session lists its OCR tracks in its
  `subtitleTracks` (`{"id": "ocr-3", "kind": "text", "automatic": true, "state": "ready"}`); the
  player is told when one changes (websocket event `playback-ocr`).
- **Routes:** `GET /api/v1/playback/ocr` (the caller's playback's OCR tracks; `session=` for a
  session, else the file its last start plays: a browser's direct play, the TV's direct play with
  the link, or the relayed stream; `content=1` adds the text), `GET /api/v1/playback/ocr/{id}` (the
  SRT, `X-OCR-State` says working, ready or failed). An id such as `ocr-3` means track 3 of the
  caller's own file: another viewer's session or file finds nothing (`404`).
- **Translation:** a ready OCR track is one more text track of the file for the
  [subtitle translation](subtitle-translation.md) (SubRip, in its language): a file whose English
  subtitles were only images had no source; once its OCR track is ready (the playback module
  announces it, `playback.ocr-track-ready`), the translation of the playing file starts from it.
  A real text track in a source language still comes first. The playback module offers the tracks
  through its contract (`playback.OCRTracks`); the translation adds them in
  `subtranslate/infrastructure/ocrsource`.
- **TV:** the TV app shows OCR tracks in its own PR (it reads the same routes).

## Quality

- **Clean dialogue** (white or yellow text with an outline, bottom of the screen) reads almost
  perfectly: on the generated test video's dialogue track both lines are read exactly (100 %
  character accuracy, CI's "Media fixtures" job, `TestFixture_OCRReadsTheDialogueAndSkipsTheSigns`).
- **Signs** (the test video's slanted coloured titles, two objects at the top) are skipped.
- Japanese text, karaoke, decorated fonts and very small text don't work: they are skipped or
  dropped.
- Auto-select still prefers a real text track over an image track that needs OCR
  ([Subtitle-aware auto-select](subtitle-autoselect.md)).

## Differences from the plan

- The plan's ranged read of only the subtitle blocks when the Cues index the subtitle track isn't
  done: it needs each cue's position inside its cluster (CueRelativePosition), which the header
  parser doesn't read, and without it every cue would read a whole video cluster. Every file uses
  the plan's other path, the paced sequential read from the viewer's position.
- The OCR SRT route takes the API's normal access checks and the caller's client id (the player
  fetches it with its headers), not a playback token; it resolves the id through the caller's
  session or direct play as the plan says.

## Code and tests

- `internal/modules/playback/domain/ocr.go` (languages, track ids, sign rule, confidence, SRT,
  when OCR is needed), `application/ocrtracks/` (the worker: queue, once per file, heat wait,
  limits), `infrastructure/ocr/` (track reading, bitmap preparation, Tesseract, the pipeline),
  `infrastructure/sqlite/ocr_tracks.go` (the table and the files), `webapi/playback_ocr.go`,
  `playback_ocr.go` (the wiring and the start's trigger).
- Tests: `domain/ocr_test.go`, `ocrtracks/service_test.go` (once per file, retry, limits, fake hot
  CPU, saves while working), `infrastructure/ocr/ocr_test.go` (preparation, the tesseract command
  with a fake one: arguments, one thread, time limit, output cap), `fixtures_test.go` (real
  Tesseract on the generated PGS fixture), `sqlite/ocr_tracks_test.go`, `webapi/playback_ocr_test.go`
  (ids resolved per session, rate limit), `playback_ocr_test.go` (a start's link to a stored SRT,
  the ready event and the contract), `subtranslate/infrastructure/ocrsource/ocrsource_test.go` (an
  OCR track becomes the translation's source),
  `ocr-tracks.test.ts` (web).
