package db

import (
	"errors"

	"gorm.io/gorm"
)

// IsRecordNotFound reports whether err says a looked-up row doesn't exist (callers outside the
// database packages don't import GORM, refactor step S-18b).
func IsRecordNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}
