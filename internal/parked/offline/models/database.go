package models

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/modules/catalog/contracts/anilist"

	"github.com/glebarez/sqlite"
	"github.com/goccy/go-json"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// FileName is the database file inside the offline folder (core.Config.Offline.Dir).
const FileName = "local.db"

// Database is the offline mode's database, opened only to read what stays useful.
type Database struct {
	db *gorm.DB
}

// Open opens <dir>/local.db, creating it if needed, and migrates its tables exactly as the old
// offline mode did (no table or column is dropped).
func Open(dir string) (*Database, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, FileName)), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("offline database: %w", err)
	}
	if err := db.AutoMigrate(All()...); err != nil {
		return nil, fmt.Errorf("offline database: migrate: %w", err)
	}
	return &Database{db: db}, nil
}

// Close closes the database.
func (d *Database) Close() error {
	sqlDB, err := d.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

// SimulatedAnimeCollection returns the anime collection of Seanime's "no account" mode (the
// "server local account" source of the profile importer). ok is false when there is none or it
// can't be read.
func (d *Database) SimulatedAnimeCollection() (collection *anilist.AnimeCollection, ok bool, err error) {
	var row SimulatedCollection
	err = d.db.Where("type = ?", "anime").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var ac anilist.AnimeCollection
	if err := json.Unmarshal(row.Value, &ac); err != nil {
		return nil, false, err
	}
	return &ac, true, nil
}
