# Data race: torrent search caches (#58)

Date: 2026-12
Files: `internal/torrents/torrent/repository.go`

## 2026-12 (data race: torrent search caches, #58)

- **Torrent search caches** (`internal/torrents/torrent/repository.go`): reloading the torrent
  providers (an extension added or removed, new settings) replaced the search cache map and
  filled it from a goroutine, while searches and the previous reload's goroutine still read it
  (a data race). The map is now cleared in place; a provider's cache is created on first use,
  as searches already did. Test: `TestReloadingProvidersWhileSearchingIsRaceFree`.
