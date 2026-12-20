package db

import "seanime/internal/shared/sqlitex"

// IsRecordNotFound reports whether err says a looked-up row doesn't exist (callers outside the
// database packages don't import GORM, refactor step S-18b).
func IsRecordNotFound(err error) bool {
	return sqlitex.IsRecordNotFound(err)
}
