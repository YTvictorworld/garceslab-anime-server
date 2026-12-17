# Stopping the manual progress tracking right after starting it works (#212)

Date: 2026-12
Files: `internal/library/playbackmanager/manual_tracking.go`, `internal/library/playbackmanager/playback_manager.go`, `internal/library/playbackmanager/progress_tracking.go`, `internal/library/playbackmanager/manual_tracking_race_test.go`, `docs/development/testing.md`

## 2026-12 (#212)

Seanime created the cancel function of the manual progress tracking inside its goroutine and
stored it without a lock, so a stop (or a progress sync, or a restart) that came before the
goroutine had stored it was lost: the tracking kept sending its state every 3 s forever, a
restart could wait for it forever, and the race detector flagged the field. Now the context and
its cancel function are created before the goroutine starts and read through a small lock
(`cancelManualTracking`), and the goroutine waits on a ticker or the cancel, so a stop ends it at
once instead of after up to 3 s.
