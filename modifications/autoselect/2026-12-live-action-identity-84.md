# Never the live action instead of the anime (#84)

Date: 2026-12
Files: `internal/torrents/autoselect/identity.go`, `internal/debrid/client/track_probe.go`, `internal/extension/hibike/torrent/types.go`, `internal/torrents/trackprobe/probe.go`, `internal/torrents/autoselect/identity_franchise.go`, `docs/features/subtitle-autoselect.md`

## 2026-12 (auto-select: never the live action instead of the anime)

- **"Is it the same work?" check** (new `internal/torrents/autoselect/identity.go`;
  `autoselect.go`, `track_select.go`; `internal/debrid/client/track_probe.go`): providers match
  releases by title and SxxEyy, so a search for an anime also returned its same-named live
  action (Yu Yu Hakusho 1992 vs the 2023 Netflix series), and the live action won when it had
  the profile's subtitle language. Every auto-select now gives each release a verdict from its
  source (anime-only indexers, anime streaming services), its name (live-action words, a year
  of another work), its length (series only: provider or MKV header vs AniList's episode
  length, ±35 %) and its pack range, before the language preferences; releases of another work
  are never auto-picked, and the pick's length is read before it is used. Without a language
  preference the debrid options are still built, so the pick is still checked. Manual picks are
  not checked.
- **Torrent results carry their source** (`internal/extension/hibike/torrent/types.go`): three
  optional fields on `AnimeTorrent`, `indexer`, `network` and `durationMs`, for extensions that
  know them. Extensions that don't set them work as before.
- **Track probe reads the length** (`internal/torrents/trackprobe/probe.go`, `cache.go`): the
  Segment Info's `Duration` (also when only the SeekHead points to it); cache v3. v1/v2 entries
  are still hits, marked `DurationUnknown`, and are only read again when the same-work check
  needs their length.
- **Franchise years** (new `internal/torrents/autoselect/identity_franchise.go`): a year in a
  series' release name before its start is accepted only when it is the start year of an
  entry reachable through AniList PREQUEL/PARENT relations (loaded through the AniList client,
  3 s limit, cached 24 h); otherwise it is another version (a remake's original). Without the
  relations, earlier years are accepted.
- See `docs/features/subtitle-autoselect.md` ("Is it the same work?"); tests in
  `autoselect/identity_test.go`, `autoselect/identity_franchise_test.go`, `trackprobe/probe_test.go`, `trackprobe/codec_test.go`.
