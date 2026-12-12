// Package models keeps the tables of the auto-downloader, a parked feature (see ../README.md), in
// seanime.db: auto_downloader_rules (the rules, as JSON of anime.AutoDownloaderRule),
// auto_downloader_profiles (the profiles, as JSON of anime.AutoDownloaderProfile) and
// auto_downloader_items (the torrents it queued). internal/host registers them with the app
// database, so the tables and their data stay. The types keep their old generated names
// (Models_*). The auto-downloader settings (models.AutoDownloaderSettings) are part of the app
// settings and stay in internal/database/models.
package models

import (
	"time"

	// The app's own models package: the tables share its BaseModel (same columns, same generated
	// type).
	"seanime/internal/database/models"
)

type AutoDownloaderRule struct {
	models.BaseModel
	Value []byte `gorm:"column:value" json:"value"`
}

type AutoDownloaderProfile struct {
	models.BaseModel
	Value []byte `gorm:"column:value" json:"value"`
}

type AutoDownloaderItem struct {
	models.BaseModel
	RuleID      uint      `gorm:"column:rule_id" json:"ruleId"`
	MediaID     int       `gorm:"column:media_id" json:"mediaId"`
	Episode     int       `gorm:"column:episode" json:"episode"`
	Link        string    `gorm:"column:link" json:"link"`
	Hash        string    `gorm:"column:hash" json:"hash"`
	Magnet      string    `gorm:"column:magnet" json:"magnet"`
	TorrentName string    `gorm:"column:torrent_name" json:"torrentName"`
	Downloaded  bool      `gorm:"column:downloaded" json:"downloaded"`
	IsDelayed   bool      `gorm:"column:is_delayed" json:"isDelayed"`
	DelayUntil  time.Time `gorm:"column:delay_until" json:"delayUntil"`
	Score       int       `gorm:"column:score" json:"score"`
	TorrentData []byte    `gorm:"column:torrent_data" json:"-"` // Serialized NormalizedTorrent
}

// All lists the models to migrate.
func All() []any {
	return []any{&AutoDownloaderRule{}, &AutoDownloaderProfile{}, &AutoDownloaderItem{}}
}
