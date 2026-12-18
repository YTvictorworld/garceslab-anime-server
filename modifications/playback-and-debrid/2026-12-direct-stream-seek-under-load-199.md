# Seeking in a direct stream no longer waits for the disk (#199)

Date: 2026-12
Files: `internal/util/http/filestream.go`, `internal/util/http/filestream_test.go`, `docs/development/testing.md`

## 2026-12 (#199)

The file cache of debrid and URL direct streams (Seanime code, `FileStream`) flushed its
temporary file to disk (`fsync`) at the end of every copy from the service, while holding its
lock. The next request, a seek, waited for that lock before sending anything: seconds when the
disk was busy. The flush is removed: the file is a cache read back through the same open file and
deleted when the stream closes. The file becomes a small interface (`cacheFile`) so the
regression test can make the flush slow; `TestNewReaderDoesNotWaitForTheDiskFlushOfAFinishedWrite`
fails without the fix.
