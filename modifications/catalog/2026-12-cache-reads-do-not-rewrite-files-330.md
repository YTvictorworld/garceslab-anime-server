# Reading the AniList cache no longer rewrites its files (#330)

Date: 2026-12
Files: `internal/util/filecache/filecache.go`, `internal/util/filecache/read_no_write_test.go`, `internal/catalog/anilistcache/characterization_fakes_test.go`

## 2026-12 (reads don't wait for the disk, #330)

- **A read of a cache bucket writes nothing** (`util/filecache/filecache.go`, `Range`, `GetAll`):
  Seanime's file cache rewrote a bucket's whole file on every read, and `GetAll` twice. The
  AniList cache reads buckets before each bounded write, and its tests read them while they
  wait. On a busy disk one rewrite of a small file was measured at up to 2.6 s, so a read that
  found the entry in memory still answered seconds late: `TestCharCacheLayerBuckets` once gave
  up after 5 s on an entry that was already cached. The file is now written only when a read
  dropped expired entries (that is still saved).
- **The cache layer tests wait longer for background writes**
  (`anilistcache/characterization_fakes_test.go`, `eventually`): 30 s instead of 5 s, since a
  background write still goes to the disk. A passing check returns at once.
- **Tests:** `TestReadingABucketDoesNotRewriteItsFile` (fails before the fix) and
  `TestReadingABucketSavesTheExpiredEntriesItDropped` in `read_no_write_test.go`.
