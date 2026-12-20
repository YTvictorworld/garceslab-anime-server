# db_bridge

Legacy helpers around the app database: the local files' cache, the per-profile auto-select hooks
and the old torrent stream history calls. Since refactor step S-19 (c) the queries are the owner
modules' table code (library, releases, playback), reached through `db.Database`; this package
only converts and caches.
