package sqlite

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"seanime/internal/modules/playback/application/ocrtracks"
	"seanime/internal/modules/playback/domain"

	"gorm.io/gorm"
)

// OcrTrack (ocr_tracks) is one OCR track (plan #100, §5.3 step 6): the file's identity, the image
// track, the language, its state and counts. Its text is an SRT file in the OCR folder.
type OcrTrack struct {
	ID         uint      `gorm:"primarykey"`
	FileKey    string    `gorm:"column:file_key;uniqueIndex:idx_ocr_tracks_file_track"`
	Track      int64     `gorm:"column:track;uniqueIndex:idx_ocr_tracks_file_track"`
	Provider   string    `gorm:"column:provider"`
	InfoHash   string    `gorm:"column:info_hash"`
	FileID     string    `gorm:"column:file_id"`
	Lang       string    `gorm:"column:lang"`
	State      string    `gorm:"column:state"`
	Kept       int       `gorm:"column:kept"`
	Dropped    int       `gorm:"column:dropped"`
	Skipped    int       `gorm:"column:skipped"`
	Bytes      int64     `gorm:"column:bytes"`
	Error      string    `gorm:"column:error"`
	UpdatedAt  time.Time `gorm:"column:updated_at"`
	LastAccess time.Time `gorm:"column:last_access"`
	Failures   int       `gorm:"column:failures"`
	RetryAfter time.Time `gorm:"column:retry_after"`
}

func (OcrTrack) TableName() string { return "ocr_tracks" }

// DefaultOCRMaxBytes caps the OCR folder: past it the least recently read tracks are removed
// (a track is tens of KB, so this is thousands of episodes).
const DefaultOCRMaxBytes int64 = 256 << 20

// OCRStore keeps the OCR tracks: rows in seanime.db, texts in dir.
type OCRStore struct {
	db       *gorm.DB
	dir      string
	maxBytes int64
	now      func() time.Time
	mu       sync.Mutex // the files and the size cap
}

var _ ocrtracks.Store = (*OCRStore)(nil)

// NewOCRStore makes the store (maxBytes 0: DefaultOCRMaxBytes).
func NewOCRStore(db *gorm.DB, dir string, maxBytes int64) *OCRStore {
	if maxBytes <= 0 {
		maxBytes = DefaultOCRMaxBytes
	}
	return &OCRStore{db: db, dir: dir, maxBytes: maxBytes, now: time.Now}
}

func (s *OCRStore) path(key string, track int64) string {
	return filepath.Join(s.dir, fmt.Sprintf("%s-%d.srt", key, track))
}

func toRecord(r OcrTrack) ocrtracks.Record {
	return ocrtracks.Record{
		File:  domain.OCRFile{Provider: r.Provider, InfoHash: r.InfoHash, FileID: r.FileID},
		Track: r.Track, Lang: r.Lang, State: domain.OCRState(r.State),
		Stats: ocrtracks.Stats{Kept: r.Kept, Dropped: r.Dropped, Skipped: r.Skipped},
		Bytes: r.Bytes, Error: r.Error, Update: r.UpdatedAt, Failures: r.Failures, RetryAfter: r.RetryAfter,
	}
}

// Get implements ocrtracks.Store.
func (s *OCRStore) Get(file domain.OCRFile, track int64) (ocrtracks.Record, bool) {
	var row OcrTrack
	if err := s.db.Where("file_key = ? AND track = ?", file.Key(), track).First(&row).Error; err != nil {
		return ocrtracks.Record{}, false
	}
	return toRecord(row), true
}

// List implements ocrtracks.Store.
func (s *OCRStore) List(file domain.OCRFile) []ocrtracks.Record {
	var rows []OcrTrack
	if err := s.db.Where("file_key = ?", file.Key()).Order("track").Find(&rows).Error; err != nil {
		return nil
	}
	out := make([]ocrtracks.Record, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRecord(r))
	}
	return out
}

func (s *OCRStore) upsert(r ocrtracks.Record, bytes int64, withBytes bool) error {
	now := s.now()
	row := OcrTrack{FileKey: r.File.Key(), Track: r.Track, Provider: r.File.Provider, InfoHash: r.File.InfoHash,
		FileID: r.File.FileID, Lang: r.Lang, State: string(r.State), Kept: r.Stats.Kept, Dropped: r.Stats.Dropped,
		Skipped: r.Stats.Skipped, Error: r.Error, UpdatedAt: now, LastAccess: now, Failures: r.Failures, RetryAfter: r.RetryAfter}
	var existing OcrTrack
	err := s.db.Where("file_key = ? AND track = ?", row.FileKey, row.Track).First(&existing).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		row.Bytes = bytes
		return s.db.Create(&row).Error
	case err != nil:
		return err
	}
	updates := map[string]any{"lang": row.Lang, "state": row.State, "kept": row.Kept, "dropped": row.Dropped,
		"skipped": row.Skipped, "error": row.Error, "updated_at": now}
	if withBytes {
		// A run's saves carry its failure count (a state change at queueing keeps the old one).
		updates["bytes"] = bytes
		updates["failures"] = row.Failures
		updates["retry_after"] = row.RetryAfter
	}
	return s.db.Model(&OcrTrack{}).Where("id = ?", existing.ID).Updates(updates).Error
}

// SetState implements ocrtracks.Store. Under the store's lock like Save: two writers of the same
// track would both find no row and both insert, and the second would hit the unique index.
func (s *OCRStore) SetState(r ocrtracks.Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.upsert(r, 0, false)
}

// Interrupted is the error of a track whose recognition the server's stop cut short.
const Interrupted = "the server stopped while recognising this track"

// Recover clears what a stop or a crash left (call it before the worker starts): tracks left
// "working" become failed (so they are tried again, and count for the cap like any finished
// track), and half-written texts are removed.
func (s *OCRStore) Recover() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.db.Model(&OcrTrack{}).Where("state = ?", string(domain.OCRWorking)).
		Updates(map[string]any{"state": string(domain.OCRFailed), "error": Interrupted}).Error
	if tmps, gerr := filepath.Glob(filepath.Join(s.dir, "*.srt.tmp")); gerr == nil {
		for _, p := range tmps {
			_ = os.Remove(p)
		}
	}
	return err
}

// Save implements ocrtracks.Store: the text (written atomically) and the row; then the folder is
// kept under its cap.
func (s *OCRStore) Save(r ocrtracks.Record, srt []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	p := s.path(r.File.Key(), r.Track)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, srt, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		return err
	}
	if err := s.upsert(r, int64(len(srt)), true); err != nil {
		return err
	}
	s.enforceCapLocked(r.File.Key(), r.Track)
	return nil
}

// ReadSRT implements ocrtracks.Store.
func (s *OCRStore) ReadSRT(file domain.OCRFile, track int64) ([]byte, error) {
	b, err := os.ReadFile(s.path(file.Key(), track))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ocrtracks.ErrNoText
	}
	return b, err
}

// Touch implements ocrtracks.Store (a read keeps the track among the recently used).
func (s *OCRStore) Touch(file domain.OCRFile, track int64) {
	_ = s.db.Model(&OcrTrack{}).Where("file_key = ? AND track = ?", file.Key(), track).Update("last_access", s.now()).Error
}

// enforceCapLocked removes the least recently read finished tracks while the folder is over its
// cap (never the one just saved, never one still being recognised).
func (s *OCRStore) enforceCapLocked(keepKey string, keepTrack int64) {
	var rows []OcrTrack
	if err := s.db.Find(&rows).Error; err != nil {
		return
	}
	var total int64
	for _, r := range rows {
		total += r.Bytes
	}
	if total <= s.maxBytes {
		return
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].LastAccess.Before(rows[j].LastAccess) })
	for _, r := range rows {
		if total <= s.maxBytes {
			return
		}
		if (r.FileKey == keepKey && r.Track == keepTrack) || r.State == string(domain.OCRWorking) {
			continue
		}
		_ = os.Remove(s.path(r.FileKey, r.Track))
		if s.db.Delete(&OcrTrack{}, r.ID).Error == nil {
			total -= r.Bytes
		}
	}
}
