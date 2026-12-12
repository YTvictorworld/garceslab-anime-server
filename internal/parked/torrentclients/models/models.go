// Package models keeps the table of the torrent clients, a parked feature (see ../README.md):
// local_torrents in seanime.db (the torrents of the built-in torrent client, with their state).
// internal/host registers it with the app database, so the table and its data stay.
package models

import (
	// The app's own models package: the tables share its BaseModel (same columns).
	"seanime/internal/database/models"
)

type LocalTorrent struct {
	models.BaseModel
	Hash           string `gorm:"column:hash;uniqueIndex" json:"hash"`
	Magnet         string `gorm:"column:magnet;type:text" json:"magnet"`
	Name           string `gorm:"column:name" json:"name"`
	Destination    string `gorm:"column:destination" json:"destination"`
	Paused         bool   `gorm:"column:paused" json:"paused"`
	QueueIndex     int    `gorm:"column:queue_index;index" json:"queueIndex"`
	ForceStart     bool   `gorm:"column:force_start" json:"forceStart"`
	Sequential     bool   `gorm:"column:sequential" json:"sequential"`
	FilePriorities string `gorm:"column:file_priorities;type:text" json:"-"`
	Length         int64  `gorm:"column:length" json:"length"`
	Completed      int64  `gorm:"column:completed" json:"completed"`
}

// All lists the models to migrate.
func All() []any { return []any{&LocalTorrent{}} }
