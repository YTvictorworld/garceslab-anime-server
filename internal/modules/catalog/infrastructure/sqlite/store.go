package sqlite

import (
	"seanime/internal/database/models"
	"sync"
	"sync/atomic"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
	"gorm.io/gorm"
)

// Store reads and writes the catalog's tables in seanime.db: the AniList account (accounts), the
// MyAnimeList account (mals), the filler episodes (media_fillers), the custom source collections
// (custom_source_collections), the metadata parents (media_metadata_parents) and the unused
// tokens. It was the catalog's part of internal/database/db.Database until refactor step
// S-19 (c); the app database of the legacy code (db.Database) uses it.
type Store struct {
	gormdb *gorm.DB
	Logger *zerolog.Logger
	// accountCache caches the AniList account.
	accountCache atomic.Pointer[models.Account]
	// mediaFillers caches the media fillers (GetCachedMediaFillers), guarded by mediaFillersMu.
	mediaFillersMu sync.Mutex
	mediaFillers   mo.Option[map[int]*MediaFillerItem]
}

// NewStore builds the store on seanime.db (gormdb).
func NewStore(gormdb *gorm.DB, logger *zerolog.Logger) *Store {
	return &Store{gormdb: gormdb, Logger: logger, mediaFillers: mo.None[map[int]*MediaFillerItem]()}
}
