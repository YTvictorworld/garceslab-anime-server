package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/shared/sqlitex"
)

// Store implements application.Store on subtranslate.db.
type Store struct {
	db *sqlitex.DB
}

var _ application.Store = (*Store)(nil)

// Open opens (creating it) subtranslate.db in dataDir and runs its migrations; an empty dataDir
// opens a database in memory (tests).
func Open(ctx context.Context, dataDir string) (*Store, error) {
	path := sqlitex.Memory
	if dataDir != "" {
		if err := os.MkdirAll(dataDir, 0o700); err != nil {
			return nil, fmt.Errorf("subtranslate store: create data dir: %w", err)
		}
		path = filepath.Join(dataDir, FileName)
	}
	db, err := sqlitex.Open(path, sqlitex.Options{
		ForeignKeys: true, BusyTimeout: 30 * time.Second, Synchronous: "NORMAL",
		MaxOpenConns: 4, MaxIdleConns: 2, ConnMaxLifetime: time.Hour, PoolForMemory: path == sqlitex.Memory,
	})
	if err != nil {
		return nil, fmt.Errorf("subtranslate store: open: %w", err)
	}
	if err := sqlitex.Migrate(ctx, db.Gorm(), Schema()); err != nil {
		db.Close()
		return nil, fmt.Errorf("subtranslate store: migrate: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

type jobRow struct {
	ID            string `gorm:"column:id;primaryKey"`
	Kind          string `gorm:"column:kind"`
	ResultKey     string `gorm:"column:result_key"`
	FileKey       string `gorm:"column:file_key"`
	Provider      string `gorm:"column:provider"`
	InfoHash      string `gorm:"column:info_hash"`
	FileID        string `gorm:"column:file_id"`
	FilePath      string `gorm:"column:file_path"`
	MediaID       int    `gorm:"column:media_id"`
	Episode       int    `gorm:"column:episode"`
	SourceTrack   int    `gorm:"column:source_track"`
	SourceUID     string `gorm:"column:source_uid"`
	SourceLang    string `gorm:"column:source_lang"`
	SourceCodec   string `gorm:"column:source_codec"`
	TargetLang    string `gorm:"column:target_lang"`
	Preset        string `gorm:"column:preset"`
	Model         string `gorm:"column:model"`
	PromptVersion int    `gorm:"column:prompt_version"`
	Status        string `gorm:"column:status"`
	LinesTotal    int    `gorm:"column:lines_total"`
	LinesDone     int    `gorm:"column:lines_done"`
	LinesFallback int    `gorm:"column:lines_fallback"`
	Error         string `gorm:"column:error"`
	Attempts      int    `gorm:"column:attempts"`
	Watched       bool   `gorm:"column:watched"`
	Seq           int64  `gorm:"column:seq"`
	CreatedAt     int64  `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt     int64  `gorm:"column:updated_at;autoUpdateTime:false;autoCreateTime:false"`
	FinishedAt    int64  `gorm:"column:finished_at"`
	LastAccessAt  int64  `gorm:"column:last_access_at"`
}

func (jobRow) TableName() string { return "subtitle_jobs" }

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMS(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.UnixMilli(v).UTC()
}

func toRow(j application.Job) jobRow {
	uid := ""
	if j.SourceUID != 0 {
		uid = strconv.FormatUint(j.SourceUID, 10)
	}
	return jobRow{ID: j.ID, Kind: j.Kind, ResultKey: j.ResultKey, FileKey: j.File.Key(), Provider: j.File.Provider, InfoHash: j.File.InfoHash,
		FileID: j.File.FileID, FilePath: j.File.FilePath, MediaID: j.MediaID, Episode: j.Episode, SourceTrack: j.SourceTrack, SourceUID: uid,
		SourceLang: j.SourceLang, SourceCodec: j.SourceCodec, TargetLang: j.Target, Preset: j.Preset, Model: j.Model, PromptVersion: j.PromptVersion,
		Status: string(j.Status), LinesTotal: j.LinesTotal, LinesDone: j.LinesDone, LinesFallback: j.LinesFallback, Error: j.Error,
		Attempts: j.Attempts, Watched: j.Watched, Seq: j.Seq, CreatedAt: ms(j.CreatedAt), UpdatedAt: ms(j.UpdatedAt), FinishedAt: ms(j.FinishedAt),
		LastAccessAt: ms(j.LastAccessAt)}
}

func fromRow(r jobRow) application.Job {
	uid, _ := strconv.ParseUint(r.SourceUID, 10, 64)
	return application.Job{ID: r.ID, Kind: r.Kind, ResultKey: r.ResultKey,
		File:    domain.FileRef{Provider: r.Provider, InfoHash: r.InfoHash, FileID: r.FileID, FilePath: r.FilePath},
		MediaID: r.MediaID, Episode: r.Episode, SourceTrack: r.SourceTrack, SourceUID: uid, SourceLang: r.SourceLang,
		SourceCodec: r.SourceCodec, Target: r.TargetLang, Preset: r.Preset, Model: r.Model, PromptVersion: r.PromptVersion,
		Status: domain.JobStatus(r.Status), LinesTotal: r.LinesTotal, LinesDone: r.LinesDone, LinesFallback: r.LinesFallback,
		Error: r.Error, Attempts: r.Attempts, Watched: r.Watched, Seq: r.Seq, CreatedAt: fromMS(r.CreatedAt), UpdatedAt: fromMS(r.UpdatedAt),
		FinishedAt: fromMS(r.FinishedAt), LastAccessAt: fromMS(r.LastAccessAt)}
}

func (s *Store) g(ctx context.Context) *gorm.DB { return s.db.Gorm().WithContext(ctx) }

// CreateJob implements application.Store. One INSERT … ON CONFLICT DO NOTHING, then a read: a
// read-then-write transaction failed under load with "database is locked (517)" (SQLite's
// BUSY_SNAPSHOT: a read transaction can't become a writer once another write landed, and the busy
// timeout doesn't help).
func (s *Store) CreateJob(ctx context.Context, j application.Job) (application.Job, bool, error) {
	row := toRow(j)
	res := s.g(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "result_key"}}, DoNothing: true}).Create(&row)
	if res.Error != nil {
		return application.Job{}, false, res.Error
	}
	if res.RowsAffected == 1 {
		return j, true, nil
	}
	var existing jobRow
	if err := s.g(ctx).Where("result_key = ?", j.ResultKey).Take(&existing).Error; err != nil {
		return application.Job{}, false, err
	}
	return fromRow(existing), false, nil
}

// GetJob implements application.Store.
func (s *Store) GetJob(ctx context.Context, id string) (application.Job, error) {
	var r jobRow
	if err := s.g(ctx).Where("id = ?", id).Take(&r).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return application.Job{}, application.ErrNotFound
		}
		return application.Job{}, err
	}
	return fromRow(r), nil
}

// ListJobs implements application.Store.
func (s *Store) ListJobs(ctx context.Context, f application.JobFilter) ([]application.Job, error) {
	q := s.g(ctx).Order("created_at DESC")
	if len(f.Statuses) > 0 {
		st := make([]string, len(f.Statuses))
		for i, v := range f.Statuses {
			st[i] = string(v)
		}
		q = q.Where("status IN ?", st)
	}
	if f.MediaID > 0 {
		q = q.Where("media_id = ?", f.MediaID)
	}
	if f.Limit > 0 {
		q = q.Limit(f.Limit)
	}
	var rows []jobRow
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]application.Job, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out, nil
}

// JobsForFile implements application.Store.
func (s *Store) JobsForFile(ctx context.Context, fileKey string) ([]application.Job, error) {
	var rows []jobRow
	if err := s.g(ctx).Where("file_key = ?", fileKey).Order("created_at").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]application.Job, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out, nil
}

// UpdateJob implements application.Store.
func (s *Store) UpdateJob(ctx context.Context, j application.Job) error {
	row := toRow(j)
	res := s.g(ctx).Select("*").Omit("id", "created_at").Where("id = ?", j.ID).Updates(&row)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return application.ErrNotFound
	}
	return nil
}

// TouchJob implements application.Store: only last_access_at changes.
func (s *Store) TouchJob(ctx context.Context, id string, at time.Time) error {
	return s.g(ctx).Model(&jobRow{}).Where("id = ?", id).Update("last_access_at", ms(at)).Error
}

// DeleteJob implements application.Store (its requests go with it).
func (s *Store) DeleteJob(ctx context.Context, id string) error {
	return s.g(ctx).Where("id = ?", id).Delete(&jobRow{}).Error
}

type requestRow struct {
	JobID      string `gorm:"column:job_id;primaryKey"`
	ProfileID  int64  `gorm:"column:profile_id;primaryKey"`
	ClientID   string `gorm:"column:client_id;primaryKey"`
	Reason     string `gorm:"column:reason;primaryKey"`
	PositionMS int64  `gorm:"column:position_ms"`
	Paused     bool   `gorm:"column:paused"`
	Watching   bool   `gorm:"column:watching"`
	UpdatedAt  int64  `gorm:"column:updated_at;autoUpdateTime:false;autoCreateTime:false"`
}

func (requestRow) TableName() string { return "subtitle_job_requests" }

// PutRequest implements application.Store (insert or update by job, profile, device, reason).
func (s *Store) PutRequest(ctx context.Context, r application.JobRequest) error {
	row := requestRow{JobID: r.JobID, ProfileID: r.ProfileID, ClientID: r.ClientID, Reason: string(r.Reason),
		PositionMS: r.Position.Milliseconds(), Paused: r.Paused, Watching: r.Watching, UpdatedAt: ms(r.UpdatedAt)}
	return s.g(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "job_id"}, {Name: "profile_id"}, {Name: "client_id"}, {Name: "reason"}},
		DoUpdates: clause.AssignmentColumns([]string{"position_ms", "paused", "watching", "updated_at"}),
	}).Create(&row).Error
}

// Requests implements application.Store.
func (s *Store) Requests(ctx context.Context, jobID string) ([]application.JobRequest, error) {
	var rows []requestRow
	if err := s.g(ctx).Where("job_id = ?", jobID).Order("updated_at").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]application.JobRequest, len(rows))
	for i, r := range rows {
		out[i] = application.JobRequest{JobID: r.JobID, ProfileID: r.ProfileID, ClientID: r.ClientID, Reason: domain.Reason(r.Reason),
			Position: time.Duration(r.PositionMS) * time.Millisecond, Paused: r.Paused, Watching: r.Watching, UpdatedAt: fromMS(r.UpdatedAt)}
	}
	return out, nil
}

// StopWatching implements application.Store.
func (s *Store) StopWatching(ctx context.Context, clientID string) error {
	if clientID == "" {
		return nil
	}
	return s.g(ctx).Model(&requestRow{}).Where("client_id = ? AND watching = 1", clientID).Update("watching", false).Error
}

type glossaryRow struct {
	MediaID   int    `gorm:"column:media_id;primaryKey"`
	Source    string `gorm:"column:source;primaryKey"`
	Target    string `gorm:"column:target"`
	Kind      string `gorm:"column:kind"`
	Origin    string `gorm:"column:origin"`
	Locked    bool   `gorm:"column:locked"`
	Review    bool   `gorm:"column:review"`
	UpdatedAt int64  `gorm:"column:updated_at;autoUpdateTime:false;autoCreateTime:false"`
}

func (glossaryRow) TableName() string { return "subtitle_glossary" }

// Glossary implements application.Store.
func (s *Store) Glossary(ctx context.Context, mediaID int) ([]domain.GlossaryEntry, error) {
	var rows []glossaryRow
	if err := s.g(ctx).Where("media_id = ?", mediaID).Order("source").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.GlossaryEntry, len(rows))
	for i, r := range rows {
		out[i] = domain.GlossaryEntry{MediaID: r.MediaID, Source: r.Source, Target: r.Target, Kind: domain.GlossaryKind(r.Kind),
			Origin: domain.GlossaryOrigin(r.Origin), Locked: r.Locked, Review: r.Review}
	}
	return out, nil
}

// SaveGlossary implements application.Store: the series' glossary becomes exactly entries.
func (s *Store) SaveGlossary(ctx context.Context, mediaID int, entries []domain.GlossaryEntry) error {
	now := time.Now().UnixMilli()
	return s.g(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("media_id = ?", mediaID).Delete(&glossaryRow{}).Error; err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, e := range entries {
			k := strings.ToLower(strings.TrimSpace(e.Source))
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			row := glossaryRow{MediaID: mediaID, Source: strings.TrimSpace(e.Source), Target: e.Target, Kind: string(e.Kind), Origin: string(e.Origin),
				Locked: e.Locked, Review: e.Review, UpdatedAt: now}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

type tmRow struct {
	MediaID     int    `gorm:"column:media_id;primaryKey"`
	TargetLang  string `gorm:"column:target_lang;primaryKey"`
	SourceNorm  string `gorm:"column:source_norm;primaryKey"`
	Translation string `gorm:"column:translation"`
	Model       string `gorm:"column:model"`
	Locked      bool   `gorm:"column:locked"`
	UpdatedAt   int64  `gorm:"column:updated_at;autoUpdateTime:false;autoCreateTime:false"`
}

func (tmRow) TableName() string { return "subtitle_tm" }

// MemoryLookup implements application.Store.
func (s *Store) MemoryLookup(ctx context.Context, mediaID int, target string, sources []string) (map[string]string, error) {
	out := map[string]string{}
	for start := 0; start < len(sources); start += 400 {
		end := start + 400
		if end > len(sources) {
			end = len(sources)
		}
		var rows []tmRow
		if err := s.g(ctx).Where("media_id = ? AND target_lang = ? AND source_norm IN ?", mediaID, strings.ToLower(target), sources[start:end]).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, r := range rows {
			out[r.SourceNorm] = r.Translation
		}
	}
	return out, nil
}

// MemoryPut implements application.Store (a locked pair is never overwritten).
func (s *Store) MemoryPut(ctx context.Context, mediaID int, target, model string, pairs map[string]string) error {
	if len(pairs) == 0 {
		return nil
	}
	now := time.Now().UnixMilli()
	return s.g(ctx).Transaction(func(tx *gorm.DB) error {
		for src, tr := range pairs {
			row := tmRow{MediaID: mediaID, TargetLang: strings.ToLower(target), SourceNorm: src, Translation: tr, Model: model, UpdatedAt: now}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "media_id"}, {Name: "target_lang"}, {Name: "source_norm"}},
				Where:     clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "subtitle_tm.locked = 0"}}},
				DoUpdates: clause.AssignmentColumns([]string{"translation", "model", "updated_at"}),
			}).Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

type airingRow struct {
	ID          int64  `gorm:"column:id;primaryKey;autoIncrement"`
	ProfileID   int64  `gorm:"column:profile_id"`
	MediaID     int    `gorm:"column:media_id"`
	Episode     int    `gorm:"column:episode"`
	AiringAt    int64  `gorm:"column:airing_at"`
	Status      string `gorm:"column:status"`
	Attempts    int    `gorm:"column:attempts"`
	NextCheckAt int64  `gorm:"column:next_check_at"`
	LastReason  string `gorm:"column:last_reason"`
	JobID       string `gorm:"column:job_id"`
	CreatedAt   int64  `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt   int64  `gorm:"column:updated_at;autoUpdateTime:false;autoCreateTime:false"`
}

func (airingRow) TableName() string { return "airing_watch" }

func airingFrom(r airingRow) application.AiringEntry {
	return application.AiringEntry{ID: r.ID, ProfileID: r.ProfileID, MediaID: r.MediaID, Episode: r.Episode, AiringAt: fromMS(r.AiringAt),
		Status: domain.AiringStatus(r.Status), Attempts: r.Attempts, NextCheckAt: fromMS(r.NextCheckAt), LastReason: r.LastReason,
		JobID: r.JobID, CreatedAt: fromMS(r.CreatedAt), UpdatedAt: fromMS(r.UpdatedAt)}
}

// PutAiring implements application.Store: inserts (ID 0) or updates an entry.
func (s *Store) PutAiring(ctx context.Context, e application.AiringEntry) (application.AiringEntry, error) {
	row := airingRow{ID: e.ID, ProfileID: e.ProfileID, MediaID: e.MediaID, Episode: e.Episode, AiringAt: ms(e.AiringAt), Status: string(e.Status),
		Attempts: e.Attempts, NextCheckAt: ms(e.NextCheckAt), LastReason: e.LastReason, JobID: e.JobID, CreatedAt: ms(e.CreatedAt), UpdatedAt: ms(e.UpdatedAt)}
	if row.ID == 0 {
		if err := s.g(ctx).Create(&row).Error; err != nil {
			return application.AiringEntry{}, err
		}
		e.ID = row.ID
		return e, nil
	}
	if err := s.g(ctx).Select("*").Omit("id", "created_at").Where("id = ?", row.ID).Updates(&row).Error; err != nil {
		return application.AiringEntry{}, err
	}
	return e, nil
}

// AiringDue implements application.Store: the open entries whose check time has come.
func (s *Store) AiringDue(ctx context.Context, now time.Time) ([]application.AiringEntry, error) {
	var rows []airingRow
	if err := s.g(ctx).Where("status IN ? AND next_check_at <= ?", []string{string(domain.AiringWaiting), string(domain.AiringQueued)}, ms(now)).
		Order("next_check_at").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]application.AiringEntry, len(rows))
	for i, r := range rows {
		out[i] = airingFrom(r)
	}
	return out, nil
}

// ListAiring implements application.Store (profile 0: every profile).
func (s *Store) ListAiring(ctx context.Context, profileID int64) ([]application.AiringEntry, error) {
	q := s.g(ctx).Order("airing_at")
	if profileID != 0 {
		q = q.Where("profile_id = ?", profileID)
	}
	var rows []airingRow
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]application.AiringEntry, len(rows))
	for i, r := range rows {
		out[i] = airingFrom(r)
	}
	return out, nil
}

// GetAiring implements application.Store.
func (s *Store) GetAiring(ctx context.Context, id int64) (application.AiringEntry, error) {
	var r airingRow
	if err := s.g(ctx).Where("id = ?", id).Take(&r).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return application.AiringEntry{}, application.ErrNotFound
		}
		return application.AiringEntry{}, err
	}
	return airingFrom(r), nil
}

// FindAiring implements application.Store.
func (s *Store) FindAiring(ctx context.Context, profileID int64, mediaID, episode int) (application.AiringEntry, error) {
	var r airingRow
	if err := s.g(ctx).Where("profile_id = ? AND media_id = ? AND episode = ?", profileID, mediaID, episode).Take(&r).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return application.AiringEntry{}, application.ErrNotFound
		}
		return application.AiringEntry{}, err
	}
	return airingFrom(r), nil
}

type settingsRow struct {
	ID        int    `gorm:"column:id;primaryKey"`
	Value     string `gorm:"column:value"`
	UpdatedAt int64  `gorm:"column:updated_at;autoUpdateTime:false;autoCreateTime:false"`
}

func (settingsRow) TableName() string { return "subtranslate_settings" }

// settingsFile is the saved form of the settings (the API key included: it never leaves the
// server).
type settingsFile struct {
	Enabled          bool              `json:"enabled"`
	URL              string            `json:"url"`
	APIKey           string            `json:"apiKey,omitempty"`
	Models           map[string]string `json:"models,omitempty"`
	DefaultPreset    string            `json:"defaultPreset,omitempty"`
	DefaultTarget    string            `json:"defaultTarget,omitempty"`
	Honorifics       string            `json:"honorifics,omitempty"`
	Signs            string            `json:"signs,omitempty"`
	MaxWaitSec       int               `json:"maxWaitSec,omitempty"`
	GapFallback      string            `json:"gapFallback,omitempty"`
	SourceLanguages  []string          `json:"sourceLanguages,omitempty"`
	PrepareNext      bool              `json:"prepareNext"`
	AiringQueue      bool              `json:"airingQueue"`
	AutoSync         bool              `json:"autoSync"`
	RetentionDays    int               `json:"retentionDays,omitempty"`
	MaxSizeMB        int               `json:"maxSizeMb,omitempty"`
	MaxLiveJobs      int               `json:"maxLiveJobs,omitempty"`
	Slots            int               `json:"slots,omitempty"`
	ContextTokens    int               `json:"contextTokens,omitempty"`
	ThermalCPUPause  int               `json:"thermalCpuPause,omitempty"`
	ThermalGPUPause  int               `json:"thermalGpuPause,omitempty"`
	ThermalCPUResume int               `json:"thermalCpuResume,omitempty"`
	ThermalGPUResume int               `json:"thermalGpuResume,omitempty"`
	BatchPauseSec    int               `json:"batchPauseSec,omitempty"`
	AllowScan        bool              `json:"allowScan"`
	NightFrom        int               `json:"nightFrom,omitempty"`
	NightTo          int               `json:"nightTo,omitempty"`
}

// LoadSettings implements application.Store (ok false: never saved).
func (s *Store) LoadSettings(ctx context.Context) (application.StoredSettings, bool, error) {
	var r settingsRow
	if err := s.g(ctx).Where("id = 1").Take(&r).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return application.StoredSettings{}, false, nil
		}
		return application.StoredSettings{}, false, err
	}
	var f settingsFile
	if err := json.Unmarshal([]byte(r.Value), &f); err != nil {
		return application.StoredSettings{}, false, fmt.Errorf("subtranslate settings: %w", err)
	}
	out := application.StoredSettings{APIKey: f.APIKey}
	out.Enabled, out.URL, out.Models, out.DefaultPreset, out.DefaultTarget = f.Enabled, f.URL, f.Models, f.DefaultPreset, f.DefaultTarget
	out.Honorifics, out.Signs, out.MaxWaitSec, out.SourceLanguages, out.GapFallback = f.Honorifics, f.Signs, f.MaxWaitSec, f.SourceLanguages, f.GapFallback
	out.PrepareNext, out.AiringQueue, out.AutoSync, out.RetentionDays, out.MaxSizeMB = f.PrepareNext, f.AiringQueue, f.AutoSync, f.RetentionDays, f.MaxSizeMB
	out.MaxLiveJobs, out.Slots, out.AllowScan, out.NightFrom, out.NightTo = f.MaxLiveJobs, f.Slots, f.AllowScan, f.NightFrom, f.NightTo
	out.ContextTokens = f.ContextTokens
	out.ThermalCPUPause, out.ThermalGPUPause, out.ThermalCPUResume, out.ThermalGPUResume = f.ThermalCPUPause, f.ThermalGPUPause, f.ThermalCPUResume, f.ThermalGPUResume
	out.BatchPauseSec = f.BatchPauseSec
	out.APIKeyConfigured = f.APIKey != ""
	return out, true, nil
}

// SaveSettings implements application.Store.
func (s *Store) SaveSettings(ctx context.Context, st application.StoredSettings) error {
	f := settingsFile{Enabled: st.Enabled, URL: st.URL, APIKey: st.APIKey, Models: st.Models, DefaultPreset: st.DefaultPreset,
		DefaultTarget: st.DefaultTarget, Honorifics: st.Honorifics, Signs: st.Signs, MaxWaitSec: st.MaxWaitSec, GapFallback: st.GapFallback, SourceLanguages: st.SourceLanguages,
		PrepareNext: st.PrepareNext, AiringQueue: st.AiringQueue, AutoSync: st.AutoSync, RetentionDays: st.RetentionDays, MaxSizeMB: st.MaxSizeMB,
		MaxLiveJobs: st.MaxLiveJobs, Slots: st.Slots, AllowScan: st.AllowScan, NightFrom: st.NightFrom, NightTo: st.NightTo,
		ContextTokens: st.ContextTokens, ThermalCPUPause: st.ThermalCPUPause, ThermalGPUPause: st.ThermalGPUPause,
		ThermalCPUResume: st.ThermalCPUResume, ThermalGPUResume: st.ThermalGPUResume, BatchPauseSec: st.BatchPauseSec}
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	row := settingsRow{ID: 1, Value: string(data), UpdatedAt: time.Now().UnixMilli()}
	return s.g(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"})}).
		Create(&row).Error
}
