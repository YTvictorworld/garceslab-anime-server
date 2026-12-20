package sqlite

import (
	"context"
	catalog "seanime/internal/modules/catalog/contracts"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// snapshot is a row of media_snapshots (global, no profile_id) in profiles.db. The table is
// created by the catalog's versioned migrations (schema.go), not by GORM.
type snapshot struct {
	MediaID     int     `gorm:"column:media_id;primaryKey"`
	MediaType   string  `gorm:"column:media_type"`
	MediaStatus *string `gorm:"column:media_status"`
	Payload     string  `gorm:"column:payload"`
	FetchedAt   int64   `gorm:"column:fetched_at"`
}

func (snapshot) TableName() string { return "media_snapshots" }

// Snapshots reads and writes media_snapshots (catalog.MediaSnapshots). The queries were
// internal/profiles/metadata's until refactor step S-19 (c), unchanged.
type Snapshots struct {
	db *gorm.DB
}

var _ catalog.MediaSnapshots = (*Snapshots)(nil)

// NewSnapshots builds the snapshot table code on profiles.db (db).
func NewSnapshots(db *gorm.DB) *Snapshots { return &Snapshots{db: db} }

// SaveSnapshots adds rows, replacing the type, status, payload and fetch time of the media that
// already have one.
func (s *Snapshots) SaveSnapshots(ctx context.Context, rows []catalog.MediaSnapshot) error {
	if len(rows) == 0 {
		return nil
	}
	out := make([]snapshot, 0, len(rows))
	for _, r := range rows {
		out = append(out, snapshot(r))
	}
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "media_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"media_type", "media_status", "payload", "fetched_at"}),
	}).Create(&out).Error
}

// LoadAnimeSnapshots returns the anime snapshots of ids, by media id, reading 500 ids at a time.
func (s *Snapshots) LoadAnimeSnapshots(ctx context.Context, ids []int) (map[int]catalog.MediaSnapshot, error) {
	ret := make(map[int]catalog.MediaSnapshot, len(ids))
	for start := 0; start < len(ids); start += 500 {
		end := min(start+500, len(ids))
		var rows []snapshot
		if err := s.db.WithContext(ctx).Where("media_type = 'ANIME' AND media_id IN ?", ids[start:end]).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, r := range rows {
			ret[r.MediaID] = catalog.MediaSnapshot(r)
		}
	}
	return ret, nil
}

// HasSnapshot reports whether a media has a snapshot.
func (s *Snapshots) HasSnapshot(ctx context.Context, id int) bool {
	var n int64
	_ = s.db.WithContext(ctx).Model(&snapshot{}).Where("media_id = ?", id).Count(&n).Error
	return n > 0
}
