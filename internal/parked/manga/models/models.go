// Package models keeps the tables of the manga reader, a parked feature (see ../README.md), in
// seanime.db: manga_mappings (a manual match between an AniList manga and a manga on a source) and
// chapter_download_queue_items (the chapters waiting to be downloaded). internal/host registers
// them with the app database, so the tables and their data stay. The types keep their old
// generated names (Models_*).
package models

import (
	// The app's own models package: the tables share its BaseModel (same columns, same generated
	// type).
	"seanime/internal/database/models"
)

type ChapterDownloadQueueItem struct {
	models.BaseModel
	Provider      string `gorm:"column:provider" json:"provider"`
	MediaID       int    `gorm:"column:media_id" json:"mediaId"`
	ChapterID     string `gorm:"column:chapter_id" json:"chapterId"`
	ChapterNumber string `gorm:"column:chapter_number" json:"chapterNumber"`
	PageData      []byte `gorm:"column:page_data" json:"pageData"` // Contains map of page index to page details
	Status        string `gorm:"column:status" json:"status"`
}

type MangaMapping struct {
	models.BaseModel
	Provider string `gorm:"column:provider" json:"provider"`
	MediaID  int    `gorm:"column:media_id" json:"mediaId"`
	MangaID  string `gorm:"column:manga_id" json:"mangaId"` // ID from search result, used to fetch chapters
}

// MangaChapterContainer was never migrated by the old code (commented out in its AutoMigrate list);
// it is kept as it was.
type MangaChapterContainer struct {
	models.BaseModel
	Provider  string `gorm:"column:provider" json:"provider"`
	MediaID   int    `gorm:"column:media_id" json:"mediaId"`
	ChapterID string `gorm:"column:chapter_id" json:"chapterId"`
	Data      []byte `gorm:"column:data" json:"data"`
}

// All lists the models to migrate (MangaChapterContainer was never migrated).
func All() []any {
	return []any{&ChapterDownloadQueueItem{}, &MangaMapping{}}
}
