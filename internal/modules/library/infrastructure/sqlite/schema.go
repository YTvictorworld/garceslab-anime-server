package sqlite

import "seanime/internal/shared/sqlitex"

// Schema is the library module's versioned migrations in profiles.db (refactor step S-20). Its
// version 1 is the snapshot of its tables as the old list of internal/profiles/store created
// them: a file made before S-20 already has them all, so it is recorded without running. It runs
// after the profiles module's (the tables reference profiles(id), the documented exception).
func Schema() sqlitex.ModuleSchema {
	return sqlitex.ModuleSchema{
		Module: "library",
		Migrations: []sqlitex.Migration{
			{Version: 1, Name: "snapshot of the library tables", Apply: sqlitex.ExecAll(schemaV1()...)},
		},
		AdoptTables: []string{"list_entries", "favourites", "custom_lists", "custom_list_items", "watch_history", "episode_progress", "activity_log"},
	}
}

// schemaV1 creates the library's tables in profiles.db.
func schemaV1() []string {
	return []string{
		`CREATE TABLE list_entries (
  id                       INTEGER PRIMARY KEY AUTOINCREMENT,
  profile_id               INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  media_type               TEXT    NOT NULL CHECK (media_type IN ('ANIME','MANGA')),
  media_id                 INTEGER NOT NULL,
  status                   TEXT    NOT NULL CHECK (status IN ('CURRENT','PLANNING','COMPLETED','DROPPED','PAUSED','REPEATING')),
  progress                 INTEGER NOT NULL DEFAULT 0 CHECK (progress >= 0),
  progress_volumes         INTEGER CHECK (progress_volumes >= 0),
  score_raw                INTEGER CHECK (score_raw BETWEEN 0 AND 100),
  repeat                   INTEGER NOT NULL DEFAULT 0 CHECK (repeat >= 0),
  private                  INTEGER NOT NULL DEFAULT 0,
  hidden_from_status_lists INTEGER NOT NULL DEFAULT 0,
  notes                    TEXT,
  started_y INTEGER, started_m INTEGER, started_d INTEGER,
  completed_y INTEGER, completed_m INTEGER, completed_d INTEGER,
  created_at               INTEGER NOT NULL,
  updated_at               INTEGER NOT NULL,
  UNIQUE (profile_id, media_id)
)`,
		`CREATE INDEX ix_entries_profile_status ON list_entries(profile_id, media_type, status, updated_at DESC)`,
		`CREATE INDEX ix_entries_media ON list_entries(media_id)`,
		`CREATE TABLE favourites (
  profile_id INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  kind       TEXT    NOT NULL CHECK (kind IN ('ANIME','MANGA','CHARACTER','STAFF','STUDIO')),
  ref_id     INTEGER NOT NULL,
  position   INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (profile_id, kind, ref_id)
)`,
		`CREATE TABLE custom_lists (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  profile_id INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  media_type TEXT    NOT NULL CHECK (media_type IN ('ANIME','MANGA')),
  name       TEXT    NOT NULL COLLATE NOCASE,
  position   INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  UNIQUE (profile_id, media_type, name)
)`,
		`CREATE TABLE custom_list_items (
  list_id  INTEGER NOT NULL REFERENCES custom_lists(id) ON DELETE CASCADE,
  entry_id INTEGER NOT NULL REFERENCES list_entries(id) ON DELETE CASCADE,
  added_at INTEGER NOT NULL,
  PRIMARY KEY (list_id, entry_id)
)`,
		`CREATE INDEX ix_custom_list_items_entry ON custom_list_items(entry_id)`,
		`CREATE TABLE watch_history (
  profile_id     INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  media_id       INTEGER NOT NULL,
  episode_number INTEGER NOT NULL,
  kind           TEXT    NOT NULL,
  filepath       TEXT,
  position_sec   REAL    NOT NULL, -- "current_time" in the plan; renamed (SQLite keyword)
  duration       REAL    NOT NULL,
  time_added     INTEGER NOT NULL,
  time_updated   INTEGER NOT NULL,
  PRIMARY KEY (profile_id, media_id)
)`,
		`CREATE INDEX ix_watch_history_recent ON watch_history(profile_id, time_updated DESC)`,
		`CREATE TABLE episode_progress (
  profile_id     INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  media_id       INTEGER NOT NULL,
  episode_number INTEGER NOT NULL,
  position_sec   REAL    NOT NULL, -- "current_time" in the plan; renamed (SQLite keyword)
  duration       REAL    NOT NULL,
  completed      INTEGER NOT NULL DEFAULT 0,
  updated_at     INTEGER NOT NULL,
  PRIMARY KEY (profile_id, media_id, episode_number)
)`,
		`CREATE TABLE activity_log (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  profile_id INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  media_type TEXT    NOT NULL,
  media_id   INTEGER NOT NULL,
  kind       TEXT    NOT NULL CHECK (kind IN ('added','status','progress','score','repeat','started','completed','deleted','imported')),
  episode    INTEGER,
  old_value  TEXT,
  new_value  TEXT,
  created_at INTEGER NOT NULL
)`,
		`CREATE INDEX ix_activity_profile_time ON activity_log(profile_id, created_at DESC)`,
	}
}

// LegacyProfilesDBTables are the statements of the old list of profiles.db (the profiles module's
// infrastructure/store, which runs it on files made before refactor step S-20) that create this
// module's tables: the same text as this module's version 1.
func LegacyProfilesDBTables() []string { return schemaV1() }
