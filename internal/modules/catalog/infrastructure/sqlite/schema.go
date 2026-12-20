// Package sqlite is the catalog's schema in profiles.db: the metadata snapshots table
// (media_snapshots, read and written by internal/profiles/metadata until it moves here).
package sqlite

import "seanime/internal/shared/sqlitex"

// Schema is the catalog module's versioned migrations in profiles.db (refactor step S-20). Its
// version 1 is the snapshot of media_snapshots as the old list of internal/profiles/store created
// it: a file made before S-20 already has it, so it is recorded without running.
func Schema() sqlitex.ModuleSchema {
	return sqlitex.ModuleSchema{
		Module: "catalog",
		Migrations: []sqlitex.Migration{
			{Version: 1, Name: "snapshot of the catalog tables", Apply: sqlitex.ExecAll(schemaV1()...)},
		},
		AdoptTables: []string{"media_snapshots"},
	}
}

// schemaV1 creates the catalog's tables in profiles.db.
func schemaV1() []string {
	return []string{
		`CREATE TABLE media_snapshots (
  media_id     INTEGER PRIMARY KEY,
  media_type   TEXT    NOT NULL CHECK (media_type IN ('ANIME','MANGA')),
  media_status TEXT,
  payload      TEXT    NOT NULL,
  fetched_at   INTEGER NOT NULL
)`,
		`CREATE INDEX ix_snapshots_refresh ON media_snapshots(media_status, fetched_at)`,
	}
}

// LegacyProfilesDBTables are the statements of the old list of profiles.db (the profiles module's
// infrastructure/store, which runs it on files made before refactor step S-20) that create this
// module's tables: the same text as this module's version 1.
func LegacyProfilesDBTables() []string { return schemaV1() }
