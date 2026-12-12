// Package models keeps the table of online streaming, a parked feature (see ../README.md):
// onlinestream_mappings in seanime.db (a manual match between an AniList anime and an anime on a
// provider). internal/host registers it with the app database, so the table and its data stay.
package models

import (
	"time"
)

// BaseModel is the id and the timestamps of the table (the same columns as
// internal/database/models.BaseModel).
type BaseModel struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type OnlinestreamMapping struct {
	BaseModel
	Provider string `gorm:"column:provider" json:"provider"`
	MediaID  int    `gorm:"column:media_id" json:"mediaId"`
	AnimeID  string `gorm:"column:anime_id" json:"anime_id"` // ID from search result, used to fetch episodes
}

// All lists the models to migrate.
func All() []any { return []any{&OnlinestreamMapping{}} }
