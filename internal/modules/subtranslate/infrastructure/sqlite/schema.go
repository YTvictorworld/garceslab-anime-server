// Package sqlite is subtranslate.db, the subtitle translation module's own database: jobs,
// who waits for them, the glossary, the translation memory, the airing queue and the server
// settings. It is a separate file, so no other database changes.
package sqlite

import "seanime/internal/shared/sqlitex"

// FileName is the database file in the data folder.
const FileName = "subtranslate.db"

// Schema is the module's versioned migrations (module "subtranslate" in schema_versions).
func Schema() sqlitex.ModuleSchema {
	return sqlitex.ModuleSchema{
		Module: "subtranslate",
		Migrations: []sqlitex.Migration{
			{Version: 1, Name: "jobs, requests, glossary, translation memory, airing queue, settings", Apply: sqlitex.ExecAll(schemaV1()...)},
		},
	}
}

func schemaV1() []string {
	return []string{
		`CREATE TABLE subtitle_jobs (
  id             TEXT    PRIMARY KEY,
  kind           TEXT    NOT NULL DEFAULT 'translate',
  result_key     TEXT    NOT NULL UNIQUE,
  file_key       TEXT    NOT NULL,
  provider       TEXT    NOT NULL,
  info_hash      TEXT    NOT NULL,
  file_id        TEXT    NOT NULL,
  file_path      TEXT    NOT NULL,
  media_id       INTEGER NOT NULL,
  episode        INTEGER NOT NULL,
  source_track   INTEGER NOT NULL DEFAULT 0,
  source_uid     TEXT    NOT NULL DEFAULT '',
  source_lang    TEXT    NOT NULL DEFAULT '',
  source_codec   TEXT    NOT NULL DEFAULT '',
  target_lang    TEXT    NOT NULL,
  preset         TEXT    NOT NULL,
  model          TEXT    NOT NULL DEFAULT '',
  prompt_version INTEGER NOT NULL,
  status         TEXT    NOT NULL,
  lines_total    INTEGER NOT NULL DEFAULT 0,
  lines_done     INTEGER NOT NULL DEFAULT 0,
  lines_fallback INTEGER NOT NULL DEFAULT 0,
  error          TEXT    NOT NULL DEFAULT '',
  attempts       INTEGER NOT NULL DEFAULT 0,
  watched        INTEGER NOT NULL DEFAULT 0,
  seq            INTEGER NOT NULL DEFAULT 0,
  created_at     INTEGER NOT NULL,
  updated_at     INTEGER NOT NULL,
  finished_at    INTEGER NOT NULL DEFAULT 0,
  last_access_at INTEGER NOT NULL DEFAULT 0
)`,
		`CREATE INDEX subtitle_jobs_status ON subtitle_jobs(status, created_at)`,
		`CREATE INDEX subtitle_jobs_file ON subtitle_jobs(file_key)`,
		`CREATE INDEX subtitle_jobs_media ON subtitle_jobs(media_id, episode)`,
		`CREATE TABLE subtitle_job_requests (
  job_id      TEXT    NOT NULL REFERENCES subtitle_jobs(id) ON DELETE CASCADE,
  profile_id  INTEGER NOT NULL,
  client_id   TEXT    NOT NULL DEFAULT '',
  reason      TEXT    NOT NULL,
  position_ms INTEGER NOT NULL DEFAULT 0,
  paused      INTEGER NOT NULL DEFAULT 0,
  watching    INTEGER NOT NULL DEFAULT 0,
  updated_at  INTEGER NOT NULL,
  PRIMARY KEY (job_id, profile_id, client_id, reason)
)`,
		`CREATE INDEX subtitle_job_requests_client ON subtitle_job_requests(client_id)`,
		`CREATE TABLE subtitle_glossary (
  media_id   INTEGER NOT NULL,
  source     TEXT    NOT NULL COLLATE NOCASE,
  target     TEXT    NOT NULL,
  kind       TEXT    NOT NULL,
  origin     TEXT    NOT NULL,
  locked     INTEGER NOT NULL DEFAULT 0,
  review     INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (media_id, source)
)`,
		`CREATE TABLE subtitle_tm (
  media_id       INTEGER NOT NULL,
  target_lang    TEXT    NOT NULL,
  source_norm    TEXT    NOT NULL,
  translation    TEXT    NOT NULL,
  model          TEXT    NOT NULL DEFAULT '',
  locked         INTEGER NOT NULL DEFAULT 0,
  updated_at     INTEGER NOT NULL,
  PRIMARY KEY (media_id, target_lang, source_norm)
)`,
		`CREATE TABLE airing_watch (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  profile_id    INTEGER NOT NULL,
  media_id      INTEGER NOT NULL,
  episode       INTEGER NOT NULL,
  airing_at     INTEGER NOT NULL,
  status        TEXT    NOT NULL,
  attempts      INTEGER NOT NULL DEFAULT 0,
  next_check_at INTEGER NOT NULL,
  last_reason   TEXT    NOT NULL DEFAULT '',
  job_id        TEXT    NOT NULL DEFAULT '',
  created_at    INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL,
  UNIQUE (profile_id, media_id, episode)
)`,
		`CREATE INDEX airing_watch_due ON airing_watch(status, next_check_at)`,
		`CREATE TABLE subtranslate_settings (
  id         INTEGER PRIMARY KEY CHECK (id = 1),
  value      TEXT    NOT NULL,
  updated_at INTEGER NOT NULL
)`,
	}
}
