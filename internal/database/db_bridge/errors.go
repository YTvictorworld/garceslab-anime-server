package db_bridge

import "seanime/internal/database/db"

// isRecordNotFound reports whether err says a looked-up row doesn't exist, without importing
// GORM here (refactor step S-19). (The functions of this package name their database
// parameter db, which hides the package.)
func isRecordNotFound(err error) bool {
	return db.IsRecordNotFound(err)
}
