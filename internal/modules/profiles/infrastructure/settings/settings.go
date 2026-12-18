// Package settings stores the per-profile settings (plan §3.7.3) in profiles.db: a whitelist of
// overrides of the global settings (profile_settings), the theme (profile_theme) and the torrent
// auto-select profile (profile_autoselect, owned by profiles until it moves with releases). GET
// /settings returns the effective settings (global + the profile's overrides, Effective); PATCH
// routes each field to the profile or to the global settings (Split). The settings' types and
// rules are the contract's (contracts/settings).
package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"seanime/internal/database/models"
	"seanime/internal/modules/catalog/contracts/anime"
	settings "seanime/internal/modules/profiles/contracts/settings"
	"seanime/internal/shared/sqlitex"
	"sync"
	"time"

	"gorm.io/gorm"
)

// The contract's types and errors under their old names, so the store reads as before the move
// (refactor step S-12). Other code imports the contract, not these.
type (
	ProfileSettings         = settings.ProfileSettings
	ProfileLibraryOverrides = settings.ProfileLibraryOverrides
	ProfileAnilistOverrides = settings.ProfileAnilistOverrides
	PlayerPrefs             = settings.PlayerPrefs
	PlayerPrefsPatch        = settings.PlayerPrefsPatch
)

const CurrentVersion = settings.CurrentVersion

var ErrInvalidSetting = settings.ErrInvalidSetting

// Effective returns a copy of global with the profile's overrides applied.
func Effective(global *models.Settings, p *ProfileSettings) *models.Settings {
	if global == nil {
		return nil
	}
	data, _ := json.Marshal(global)
	var ret models.Settings
	_ = json.Unmarshal(data, &ret)
	ret.ID = global.ID
	ret.CreatedAt, ret.UpdatedAt = global.CreatedAt, global.UpdatedAt
	if p == nil {
		return &ret
	}
	if l := p.Library; l != nil && ret.Library != nil {
		setBool(&ret.Library.AutoUpdateProgress, l.AutoUpdateProgress)
		setBool(&ret.Library.AutoPlayNextEpisode, l.AutoPlayNextEpisode)
		setBool(&ret.Library.EnableWatchContinuity, l.EnableWatchContinuity)
		if l.DefaultPlaybackSource != nil {
			ret.Library.DefaultPlaybackSource = *l.DefaultPlaybackSource
		}
	}
	if a := p.Anilist; a != nil && ret.Anilist != nil {
		setBool(&ret.Anilist.HideAudienceScore, a.HideAudienceScore)
		setBool(&ret.Anilist.EnableAdultContent, a.EnableAdultContent)
		setBool(&ret.Anilist.BlurAdultContent, a.BlurAdultContent)
	}
	return &ret
}

func setBool(dst *bool, v *bool) {
	if v != nil {
		*dst = *v
	}
}

// Split takes the per-profile fields out of next (a full settings body saved by a
// profile): it returns them as overrides on top of current and puts the previous
// global values back into next, so a profile never changes another's defaults.
func Split(prevGlobal, next *models.Settings, current *ProfileSettings) *ProfileSettings {
	ret := current.Clone()
	if next == nil {
		return ret
	}
	if next.Library != nil {
		if ret.Library == nil {
			ret.Library = &ProfileLibraryOverrides{}
		}
		ret.Library.AutoUpdateProgress = new(next.Library.AutoUpdateProgress)
		ret.Library.AutoPlayNextEpisode = new(next.Library.AutoPlayNextEpisode)
		ret.Library.EnableWatchContinuity = new(next.Library.EnableWatchContinuity)
		ret.Library.DefaultPlaybackSource = new(next.Library.DefaultPlaybackSource)
		if prevGlobal != nil && prevGlobal.Library != nil {
			next.Library.AutoUpdateProgress = prevGlobal.Library.AutoUpdateProgress
			next.Library.AutoPlayNextEpisode = prevGlobal.Library.AutoPlayNextEpisode
			next.Library.EnableWatchContinuity = prevGlobal.Library.EnableWatchContinuity
			next.Library.DefaultPlaybackSource = prevGlobal.Library.DefaultPlaybackSource
		}
	}
	if next.Anilist != nil {
		if ret.Anilist == nil {
			ret.Anilist = &ProfileAnilistOverrides{}
		}
		ret.Anilist.HideAudienceScore = new(next.Anilist.HideAudienceScore)
		ret.Anilist.EnableAdultContent = new(next.Anilist.EnableAdultContent)
		ret.Anilist.BlurAdultContent = new(next.Anilist.BlurAdultContent)
		if prevGlobal != nil && prevGlobal.Anilist != nil {
			next.Anilist.HideAudienceScore = prevGlobal.Anilist.HideAudienceScore
			next.Anilist.EnableAdultContent = prevGlobal.Anilist.EnableAdultContent
			next.Anilist.BlurAdultContent = prevGlobal.Anilist.BlurAdultContent
		}
	}
	return ret
}

//----------------------------------------------------------------------------------------------------------------------
// Store

type valueRow struct {
	ProfileID int64  `gorm:"column:profile_id;primaryKey"`
	Version   int    `gorm:"column:version"`
	Value     string `gorm:"column:value"`
	UpdatedAt int64  `gorm:"column:updated_at"`
}

type Store struct {
	db  *gorm.DB
	now func() time.Time

	mu    sync.RWMutex
	cache map[int64]*ProfileSettings

	// playerMu serialises player preference patches (read-modify-write).
	playerMu sync.Mutex
}

// NewStore builds the store on profiles.db (opened by internal/host).
func NewStore(db *sqlitex.DB) *Store {
	return &Store{db: db.Gorm(), now: time.Now, cache: map[int64]*ProfileSettings{}}
}

// Effective is the package's Effective, for the code that holds the store through an interface.
func (s *Store) Effective(global *models.Settings, p *ProfileSettings) *models.Settings {
	return Effective(global, p)
}

// Split is the package's Split, for the code that holds the store through an interface.
func (s *Store) Split(prevGlobal, next *models.Settings, current *ProfileSettings) *ProfileSettings {
	return Split(prevGlobal, next, current)
}

func (s *Store) read(ctx context.Context, table string, profileID int64, out any) (bool, error) {
	var rows []valueRow
	if err := s.db.WithContext(ctx).Table(table).Select("profile_id, value, updated_at").
		Where("profile_id = ?", profileID).Limit(1).Find(&rows).Error; err != nil {
		return false, err
	}
	if len(rows) == 0 {
		return false, nil
	}
	if err := json.Unmarshal([]byte(rows[0].Value), out); err != nil {
		return false, fmt.Errorf("profiles settings: corrupt %s for profile %d: %w", table, profileID, err)
	}
	return true, nil
}

func (s *Store) write(ctx context.Context, table string, profileID int64, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	now := s.now().Unix()
	if table == "profile_settings" {
		return s.db.WithContext(ctx).Exec(`INSERT INTO profile_settings (profile_id, version, value, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT(profile_id) DO UPDATE SET version = excluded.version, value = excluded.value, updated_at = excluded.updated_at`,
			profileID, CurrentVersion, string(data), now).Error
	}
	return s.db.WithContext(ctx).Exec(`INSERT INTO `+table+` (profile_id, value, updated_at) VALUES (?, ?, ?)
ON CONFLICT(profile_id) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, profileID, string(data), now).Error
}

// RawTheme and RawAutoSelect return the profile's theme and auto-select JSON exactly as stored
// (nil when there is none or it isn't valid JSON); the profile export copies them as they are.
func (s *Store) RawTheme(ctx context.Context, profileID int64) json.RawMessage {
	return s.raw(ctx, "profile_theme", profileID)
}

func (s *Store) RawAutoSelect(ctx context.Context, profileID int64) json.RawMessage {
	return s.raw(ctx, "profile_autoselect", profileID)
}

// raw returns the JSON stored for a profile in one of the per-profile value tables
// (profile_theme, profile_autoselect), exactly as stored; nil when there is none or it isn't
// valid JSON (moved here from internal/profiles/importer in refactor step S-17d).
func (s *Store) raw(ctx context.Context, table string, profileID int64) json.RawMessage {
	var rows []rawValue
	_ = s.db.WithContext(ctx).Table(table).Select("value").Where("profile_id = ?", profileID).Limit(1).Find(&rows).Error
	if len(rows) == 0 || !json.Valid([]byte(rows[0].Value)) {
		return nil
	}
	return json.RawMessage(rows[0].Value)
}

type rawValue struct {
	Value string `gorm:"column:value"`
}

// Get returns a copy of the profile's settings (empty overrides if none).
func (s *Store) Get(ctx context.Context, profileID int64) (*ProfileSettings, error) {
	s.mu.RLock()
	cached, ok := s.cache[profileID]
	s.mu.RUnlock()
	if ok {
		return cached.Clone(), nil
	}
	ret := &ProfileSettings{}
	if _, err := s.read(ctx, "profile_settings", profileID, ret); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.cache[profileID] = ret.Clone()
	s.mu.Unlock()
	return ret, nil
}

// Save validates and stores the profile's settings.
func (s *Store) Save(ctx context.Context, profileID int64, v *ProfileSettings) error {
	if err := v.Validate(); err != nil {
		return err
	}
	err := s.write(ctx, "profile_settings", profileID, v)
	s.mu.Lock()
	delete(s.cache, profileID)
	s.mu.Unlock()
	return err
}

// Forget drops the cached settings of a profile (purged).
func (s *Store) Forget(profileID int64) {
	s.mu.Lock()
	delete(s.cache, profileID)
	s.mu.Unlock()
}

// Theme returns the profile's theme (found=false: use the global one).
func (s *Store) Theme(ctx context.Context, profileID int64) (*models.Theme, bool, error) {
	var t models.Theme
	found, err := s.read(ctx, "profile_theme", profileID, &t)
	if err != nil || !found {
		return nil, false, err
	}
	return &t, true, nil
}

func (s *Store) SaveTheme(ctx context.Context, profileID int64, t *models.Theme) error {
	return s.write(ctx, "profile_theme", profileID, t)
}

// AutoSelect returns the profile's torrent auto-select profile (found=false: none).
func (s *Store) AutoSelect(ctx context.Context, profileID int64) (*anime.AutoSelectProfile, bool, error) {
	var p anime.AutoSelectProfile
	found, err := s.read(ctx, "profile_autoselect", profileID, &p)
	if err != nil || !found {
		return nil, false, err
	}
	p.DbID = 1 // "exists" for db_bridge.FindAutoSelectProfile
	return &p, true, nil
}

func (s *Store) SaveAutoSelect(ctx context.Context, profileID int64, p *anime.AutoSelectProfile) error {
	if p == nil {
		return fmt.Errorf("%w: empty auto-select profile", ErrInvalidSetting)
	}
	return s.write(ctx, "profile_autoselect", profileID, p)
}

func (s *Store) DeleteAutoSelect(ctx context.Context, profileID int64) error {
	return s.db.WithContext(ctx).Exec("DELETE FROM profile_autoselect WHERE profile_id = ?", profileID).Error
}
