// Package models keeps the tables of the local library scanner, a parked feature (see
// ../README.md), in seanime.db: scan_summaries (the summary of each scan, as JSON of
// contracts/summary.ScanSummary) and shelved_local_files (files of a library folder that was
// missing during a scan, kept to bring back on the next one). internal/host registers them with
// the app database, so the tables and their data stay. The types keep their old generated names
// (Models_*). The scanned files themselves (local_files) stay in internal/database/models: the
// library collection, the anime entries and the TV app still read them.
package models

import (
	// The app's own models package: the tables share its BaseModel (same columns, same generated
	// type).
	"seanime/internal/database/models"
)

type ShelvedLocalFiles struct {
	models.BaseModel
	Value []byte `gorm:"column:value" json:"value"`
}

type ScanSummary struct {
	models.BaseModel
	Value []byte `gorm:"column:value" json:"value"`
}

// All lists the models to migrate.
func All() []any {
	return []any{&ShelvedLocalFiles{}, &ScanSummary{}}
}
