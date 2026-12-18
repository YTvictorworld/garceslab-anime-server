# The transcoder answers when ffprobe fails, and a settings save always applies (#244, #246, #247)

Date: 2026-12
Files: `internal/modules/playback/infrastructure/transcoder/cassette/keyframe.go`, `internal/modules/playback/infrastructure/transcoder/cassette/session.go`, `internal/modules/playback/infrastructure/transcoder/cassette/keyframe_test.go`, `internal/modules/playback/infrastructure/transcoder/repository.go`, `internal/modules/playback/infrastructure/transcoder/transcode.go`, `internal/modules/playback/infrastructure/transcoder/restart_settings_test.go`, `internal/modules/playback/infrastructure/transcoder/cassette/cassette.go`, `internal/modules/playback/infrastructure/transcoder/cassette/destroy_test.go`, `docs/development/testing.md`

## 2026-12 (#244, #246, #247)

- **A transcoded local file no longer waits forever when ffprobe can't run**
  (`cassette/keyframe.go`, `cassette/session.go`): Seanime's transcoder read a file's keyframes
  with ffprobe in a goroutine and made the requests wait for the first ones. When ffprobe couldn't
  start (a wrong path in the settings, or missing), or read no keyframe and the duration fallback
  failed too, nothing woke the requests, and the stuck index stayed cached, so every later request
  for the file waited too. Now the requests get the error, the failed index is forgotten (the next
  request tries again), ffprobe is reaped, and the keyframes file is written from a copy taken
  under the index's lock (the old copy raced with the waiting requests). See
  `docs/development/testing.md`; tests in `cassette/keyframe_test.go`.
- **Saving the transcoding settings always applies them** (`repository.go`, `transcode.go`): a
  settings save, a transcode request and a stream shutdown each restart the transcoder, one at a
  time, but the request and the shutdown read the settings before waiting for their turn. One
  that waited while a save restarted the transcoder then restarted it again with the previous
  settings. The restart now reads the settings once it is its turn. Test
  `TestTranscoderRestartUsesTheSettingsSavedWhileItWaited` (`restart_settings_test.go`).
- **No ffmpeg left running after a settings save** (`cassette/cassette.go`, `cassette/session.go`):
  a request keeps the transcoder it started with. When a settings save or a stream shutdown
  destroyed it, Seanime's transcoder still let the request create a new session in it, or a new
  encoding pipeline in a destroyed session, and that ffmpeg was never stopped. A destroyed
  transcoder and a destroyed session now refuse new work with an error (the player asks again
  and gets the current transcoder) and start nothing. Tests in `cassette/destroy_test.go`.
