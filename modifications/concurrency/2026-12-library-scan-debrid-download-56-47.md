# Data races: library scan and debrid download tests (#56, #47)

Date: 2026-12
Files: `internal/library/scanner/hydrator.go`, `internal/library/summary/scan_summary.go`, `internal/debrid/client/download_test.go`

## 2026-12 (data races: library scan and debrid download tests, #56, #47)

- **Library scan, files of the same anime** (`internal/library/scanner/hydrator.go`): the files
  of one anime are hydrated in parallel, and each one assigned the media and media ID shared by
  the whole group after the hydration hooks. That was a data race, and a hook's media for one
  file could leak into the other files of the same anime. Each file now works on its own copy.
  Test: `scanner/hydrator_parallel_test.go`.
- **Scan summary** (`internal/library/summary/scan_summary.go`): the matcher and the hydrator log
  to the scan summary from many goroutines; the log list is now guarded by a mutex, so no entry
  is lost (before, a test with 1000 concurrent logs kept about a third). Test:
  `summary/scan_summary_test.go`.
- **Debrid download tests** (`internal/debrid/client/download_test.go`, `repository_test.go`):
  the tests now wait until the download goroutine has finished before they restore the global
  hook manager and retry settings. Production code is unchanged: the global hook manager is set
  once at start-up, before any download can run.
