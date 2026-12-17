# While AniList is down, the cached list is your own and cached anime are found again (#184, #185)

Date: 2026-12
Files: `internal/catalog/anilistcache/cachelayer.go`, `internal/catalog/anilistcache/cachelayer_queue.go`, `internal/catalog/anilistcache/cachelayer_characterization_test.go`, `internal/catalog/anilistcache/cachelayer_test.go`, `docs/development/testing.md`

## 2026-12 (collection caches per user, relations fallback, #184 and #185)

- **One cached list per AniList account** (#185, `CacheLayer.AnimeCollection`,
  `MangaCollection`, `AnimeCollectionWithRelations` in
  `internal/catalog/anilistcache/cachelayer.go`): Seanime cached the anime and manga collections
  under one key (`collection-nil`) whatever the user name, so after switching AniList accounts,
  while AniList was unreachable, the other account's list could be shown. They are now cached
  under the user name (`collection-<name>`, `collection-relations-<name>`, like the tag lists).
  The cache layer remembers the user name of the last collection request; the fallbacks that read
  a cached collection back (a single anime or manga from the cached lists, a list change queued
  while AniList is down patching the cached list) use that user's collections.
- **Relations fallback** (#184, `extractBaseAnimeFromCollection`): the second fallback for a
  single anime, the cached "anime list with relations" (the scanner's), was looked up under the
  plain list's key and never found. It is now looked up under the key it is stored under.
- **After upgrading:** the lists cached before are under the old key, so the first time AniList
  is unreachable before the server has fetched your lists once, there is no cached list (a
  one-time miss); the next successful fetch caches them under the new key.
- **Tests:** `TestCharCacheLayerCollections` is the regression test of both; the queue tests in
  `cachelayer_test.go` read the cached collection under the user's key. See
  `../../docs/development/testing.md`.
