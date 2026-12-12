// Package models keeps the database of offline mode, a parked feature (see ../README.md):
// <data dir>/offline/local.db. The tables stay as they were, so an existing database opens the
// same and its data is there if the feature comes back. Only internal/host imports this package.
//
// The columns that held JSON (anime metadata, chapter containers, image paths) were custom Go
// types in the old code (internal/local, tag before-parking); here they are plain []byte, which
// GORM maps to the same SQLite column type (blob), so AutoMigrate changes nothing.
package models

import (
	"time"
)

// BaseModel is the id and the timestamps of every table.
type BaseModel struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Settings is the offline mode's own settings row (table settings of local.db): whether there
// were local changes to send to AniList.
type Settings struct {
	BaseModel
	Updated bool `gorm:"column:updated" json:"updated"`
}

// LocalCollection is an AniList collection kept for offline use (type "anime" or "manga").
type LocalCollection struct {
	BaseModel
	Type  string `gorm:"column:type" json:"type"`
	Value []byte `gorm:"column:value" json:"value"`
}

// TrackedMedia is an anime or manga the user chose to keep offline.
type TrackedMedia struct {
	BaseModel
	MediaId int    `gorm:"column:media_id" json:"mediaId"`
	Type    string `gorm:"column:type" json:"type"`
}

// AnimeSnapshot is what offline mode saved of an anime: metadata and image paths.
type AnimeSnapshot struct {
	BaseModel
	MediaId           int    `gorm:"column:media_id" json:"mediaId"`
	AnimeMetadata     []byte `gorm:"column:anime_metadata" json:"animeMetadata"`
	BannerImagePath   string `gorm:"column:banner_image_path" json:"bannerImagePath"`
	CoverImagePath    string `gorm:"column:cover_image_path" json:"coverImagePath"`
	EpisodeImagePaths []byte `gorm:"column:episode_image_paths" json:"episodeImagePaths"`
	ReferenceKey      string `gorm:"column:reference_key" json:"referenceKey"`
}

// MangaSnapshot is what offline mode saved of a manga: chapter containers and image paths.
type MangaSnapshot struct {
	BaseModel
	MediaId           int    `gorm:"column:media_id" json:"mediaId"`
	ChapterContainers []byte `gorm:"column:chapter_Containers" json:"chapterContainers"`
	BannerImagePath   string `gorm:"column:banner_image_path" json:"bannerImagePath"`
	CoverImagePath    string `gorm:"column:cover_image_path" json:"coverImagePath"`
	ReferenceKey      string `gorm:"column:reference_key" json:"referenceKey"`
}

// SimulatedCollection is the AniList-shaped collection of Seanime's "no account" mode (type
// "anime" or "manga"). Creating a profile can still import the anime one (see Database).
type SimulatedCollection struct {
	BaseModel
	Type  string `gorm:"column:type" json:"type"`
	Value []byte `gorm:"column:value" json:"value"`
}

// All lists the models in the order the old code migrated them.
func All() []any {
	return []any{
		&Settings{},
		&LocalCollection{},
		&SimulatedCollection{},
		&AnimeSnapshot{},
		&MangaSnapshot{},
		&TrackedMedia{},
	}
}
