package sqlite

import (
	"seanime/internal/database/models"
	"time"
)

// The catalog's GORM models in seanime.db that only its table code uses (they were in
// internal/database/models until refactor step S-19 (c)). Each keeps its table name written out,
// so moving or renaming the type never renames the table. The catalog's models that other code
// also uses (Account, Mal, CustomSourceCollection, MediaMetadataParent) stay in
// internal/database/models.

// Token was never migrated (no table): UpsertToken is unused, kept as it was.
type Token struct {
	models.BaseModel
	Value string `json:"value"`
}

func (Token) TableName() string { return "tokens" }

type MediaFiller struct {
	models.BaseModel
	Provider      string    `gorm:"column:provider" json:"provider"`
	Slug          string    `gorm:"column:slug" json:"slug"`
	MediaID       int       `gorm:"column:media_id" json:"mediaId"`
	LastFetchedAt time.Time `gorm:"column:last_fetched_at" json:"lastFetchedAt"`
	Data          []byte    `gorm:"column:data" json:"data"`
}

func (MediaFiller) TableName() string { return "media_fillers" }

type CustomSourceIdentifier struct {
	models.BaseModel
	ExtensionId string `gorm:"column:extension_id;index" json:"extensionId"`
	Value       int    `gorm:"column:value;index" json:"value"`
}

func (CustomSourceIdentifier) TableName() string { return "custom_source_identifiers" }
