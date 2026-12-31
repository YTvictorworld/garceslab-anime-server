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
	ProfileSettings               = settings.ProfileSettings
	ProfileLibraryOverrides       = settings.ProfileLibraryOverrides
	ProfileAnilistOverrides       = settings.ProfileAnilistOverrides
	ProfileTorrentstreamOverrides = settings.ProfileTorrentstreamOverrides
	ProfileDebridOverrides        = settings.ProfileDebridOverrides
	PlayerPrefs                   = settings.PlayerPrefs
	PlayerPrefsPatch              = settings.PlayerPrefsPatch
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
		setBool(&ret.Library.DisableAnimeCardTrailers, l.DisableAnimeCardTrailers)
		setBool(&ret.Library.ShowTorrentAvailability, l.ShowTorrentAvailability)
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

func setString(dst *string, v *string) {
	if v != nil {
		*dst = *v
	}
}

// EffectiveDebrid returns a copy of the debrid settings with the profile's streaming preferences
// applied (#101). The service, its key and whether it is on are the server's.
func EffectiveDebrid(global *models.DebridSettings, p *ProfileSettings) *models.DebridSettings {
	if global == nil {
		return nil
	}
	ret := *global
	if p == nil || p.Debrid == nil {
		return &ret
	}
	setBool(&ret.StreamAutoSelect, p.Debrid.StreamAutoSelect)
	setString(&ret.StreamPreferredResolution, p.Debrid.StreamPreferredResolution)
	setBool(&ret.IncludeDebridStreamInLibrary, p.Debrid.IncludeDebridStreamInLibrary)
	return &ret
}

// EffectiveTorrentstream returns a copy of the torrent streaming settings with the profile's
// preferences applied (#101). The torrent client and whether streaming is on are the server's.
func EffectiveTorrentstream(global *models.TorrentstreamSettings, p *ProfileSettings) *models.TorrentstreamSettings {
	if global == nil {
		return nil
	}
	ret := *global
	if p == nil || p.Torrentstream == nil {
		return &ret
	}
	setBool(&ret.AutoSelect, p.Torrentstream.AutoSelect)
	setString(&ret.PreferredResolution, p.Torrentstream.PreferredResolution)
	setBool(&ret.IncludeInLibrary, p.Torrentstream.IncludeInLibrary)
	return &ret
}

// ViewerDefaults are the server's values of every per-profile field, read from the global
// settings (nil ones are skipped): what a new profile starts with, and what every profile got
// once when the viewer settings became per profile (#101).
func ViewerDefaults(global *models.Settings, debrid *models.DebridSettings, ts *models.TorrentstreamSettings) *ProfileSettings {
	ret := &ProfileSettings{}
	if global != nil && global.Library != nil {
		l := global.Library
		ret.Library = &ProfileLibraryOverrides{
			AutoUpdateProgress:       new(l.AutoUpdateProgress),
			AutoPlayNextEpisode:      new(l.AutoPlayNextEpisode),
			EnableWatchContinuity:    new(l.EnableWatchContinuity),
			DefaultPlaybackSource:    new(l.DefaultPlaybackSource),
			DisableAnimeCardTrailers: new(l.DisableAnimeCardTrailers),
			ShowTorrentAvailability:  new(l.ShowTorrentAvailability),
		}
	}
	if global != nil && global.Anilist != nil {
		a := global.Anilist
		ret.Anilist = &ProfileAnilistOverrides{
			HideAudienceScore:  new(a.HideAudienceScore),
			EnableAdultContent: new(a.EnableAdultContent),
			BlurAdultContent:   new(a.BlurAdultContent),
		}
	}
	if ts != nil {
		ret.Torrentstream = &ProfileTorrentstreamOverrides{
			AutoSelect:          new(ts.AutoSelect),
			PreferredResolution: new(validResolution(ts.PreferredResolution)),
			IncludeInLibrary:    new(ts.IncludeInLibrary),
		}
	}
	if debrid != nil {
		ret.Debrid = &ProfileDebridOverrides{
			StreamAutoSelect:             new(debrid.StreamAutoSelect),
			StreamPreferredResolution:    new(validResolution(debrid.StreamPreferredResolution)),
			IncludeDebridStreamInLibrary: new(debrid.IncludeDebridStreamInLibrary),
		}
	}
	return ret
}

// validResolution keeps a global resolution a profile may store ("" = the highest otherwise), so
// an odd value saved by an old build never makes a profile's settings invalid.
func validResolution(v string) string {
	for _, r := range settings.StreamResolutions() {
		if v == r {
			return v
		}
	}
	return ""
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
		ret.Library.DisableAnimeCardTrailers = new(next.Library.DisableAnimeCardTrailers)
		ret.Library.ShowTorrentAvailability = new(next.Library.ShowTorrentAvailability)
		restoreLibraryViewerFields(prevGlobal, next)
	}
	if next.Anilist != nil {
		if ret.Anilist == nil {
			ret.Anilist = &ProfileAnilistOverrides{}
		}
		ret.Anilist.HideAudienceScore = new(next.Anilist.HideAudienceScore)
		ret.Anilist.EnableAdultContent = new(next.Anilist.EnableAdultContent)
		ret.Anilist.BlurAdultContent = new(next.Anilist.BlurAdultContent)
		restoreAnilistViewerFields(prevGlobal, next)
	}
	return ret
}

func restoreLibraryViewerFields(prevGlobal, next *models.Settings) {
	if prevGlobal == nil || prevGlobal.Library == nil || next == nil || next.Library == nil {
		return
	}
	next.Library.AutoUpdateProgress = prevGlobal.Library.AutoUpdateProgress
	next.Library.AutoPlayNextEpisode = prevGlobal.Library.AutoPlayNextEpisode
	next.Library.EnableWatchContinuity = prevGlobal.Library.EnableWatchContinuity
	next.Library.DefaultPlaybackSource = prevGlobal.Library.DefaultPlaybackSource
	next.Library.DisableAnimeCardTrailers = prevGlobal.Library.DisableAnimeCardTrailers
	next.Library.ShowTorrentAvailability = prevGlobal.Library.ShowTorrentAvailability
}

func restoreAnilistViewerFields(prevGlobal, next *models.Settings) {
	if prevGlobal == nil || prevGlobal.Anilist == nil || next == nil || next.Anilist == nil {
		return
	}
	next.Anilist.HideAudienceScore = prevGlobal.Anilist.HideAudienceScore
	next.Anilist.EnableAdultContent = prevGlobal.Anilist.EnableAdultContent
	next.Anilist.BlurAdultContent = prevGlobal.Anilist.BlurAdultContent
}

// ViewerFieldsChanged reports whether a full settings body (next) changes a per-profile field
// of the global settings (prevGlobal). A request without a profile may not (#101: the global
// values are the server's defaults, never written from a viewer).
func ViewerFieldsChanged(prevGlobal, next *models.Settings) bool {
	if next == nil {
		return false
	}
	var pl, nl models.LibrarySettings
	var pa, na models.AnilistSettings
	if prevGlobal != nil && prevGlobal.Library != nil {
		pl = *prevGlobal.Library
	}
	if prevGlobal != nil && prevGlobal.Anilist != nil {
		pa = *prevGlobal.Anilist
	}
	if next.Library != nil {
		nl = *next.Library
		if pl.AutoUpdateProgress != nl.AutoUpdateProgress || pl.AutoPlayNextEpisode != nl.AutoPlayNextEpisode ||
			pl.EnableWatchContinuity != nl.EnableWatchContinuity || pl.DefaultPlaybackSource != nl.DefaultPlaybackSource ||
			pl.DisableAnimeCardTrailers != nl.DisableAnimeCardTrailers || pl.ShowTorrentAvailability != nl.ShowTorrentAvailability {
			return true
		}
	}
	if next.Anilist != nil {
		na = *next.Anilist
		if pa.HideAudienceScore != na.HideAudienceScore || pa.EnableAdultContent != na.EnableAdultContent ||
			pa.BlurAdultContent != na.BlurAdultContent {
			return true
		}
	}
	return false
}

// SplitDebrid takes the profile's streaming preferences out of a debrid settings body (next):
// it returns them as overrides on top of current and puts the previous global values back into
// next (#101).
func SplitDebrid(prev, next *models.DebridSettings, current *ProfileSettings) *ProfileSettings {
	ret := current.Clone()
	if next == nil {
		return ret
	}
	ret.Debrid = &ProfileDebridOverrides{
		StreamAutoSelect:             new(next.StreamAutoSelect),
		StreamPreferredResolution:    new(next.StreamPreferredResolution),
		IncludeDebridStreamInLibrary: new(next.IncludeDebridStreamInLibrary),
	}
	RestoreDebridViewerFields(prev, next)
	return ret
}

// RestoreDebridViewerFields puts prev's per-profile fields back into next.
func RestoreDebridViewerFields(prev, next *models.DebridSettings) {
	if prev == nil || next == nil {
		return
	}
	next.StreamAutoSelect = prev.StreamAutoSelect
	next.StreamPreferredResolution = prev.StreamPreferredResolution
	next.IncludeDebridStreamInLibrary = prev.IncludeDebridStreamInLibrary
}

// DebridViewerFieldsChanged reports whether next changes one of prev's per-profile fields.
func DebridViewerFieldsChanged(prev, next *models.DebridSettings) bool {
	if next == nil {
		return false
	}
	var p models.DebridSettings
	if prev != nil {
		p = *prev
	}
	return p.StreamAutoSelect != next.StreamAutoSelect || p.StreamPreferredResolution != next.StreamPreferredResolution ||
		p.IncludeDebridStreamInLibrary != next.IncludeDebridStreamInLibrary
}

// SplitTorrentstream is SplitDebrid for the torrent streaming settings.
func SplitTorrentstream(prev, next *models.TorrentstreamSettings, current *ProfileSettings) *ProfileSettings {
	ret := current.Clone()
	if next == nil {
		return ret
	}
	ret.Torrentstream = &ProfileTorrentstreamOverrides{
		AutoSelect:          new(next.AutoSelect),
		PreferredResolution: new(next.PreferredResolution),
		IncludeInLibrary:    new(next.IncludeInLibrary),
	}
	RestoreTorrentstreamViewerFields(prev, next)
	return ret
}

// RestoreTorrentstreamViewerFields puts prev's per-profile fields back into next.
func RestoreTorrentstreamViewerFields(prev, next *models.TorrentstreamSettings) {
	if prev == nil || next == nil {
		return
	}
	next.AutoSelect = prev.AutoSelect
	next.PreferredResolution = prev.PreferredResolution
	next.IncludeInLibrary = prev.IncludeInLibrary
}

// TorrentstreamViewerFieldsChanged reports whether next changes one of prev's per-profile fields.
func TorrentstreamViewerFieldsChanged(prev, next *models.TorrentstreamSettings) bool {
	if next == nil {
		return false
	}
	var p models.TorrentstreamSettings
	if prev != nil {
		p = *prev
	}
	return p.AutoSelect != next.AutoSelect || p.PreferredResolution != next.PreferredResolution ||
		p.IncludeInLibrary != next.IncludeInLibrary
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

	// updateMu serialises every read-modify-write of a profile's settings row (Update and the
	// player preference patches), so two saves at the same time (the portal and a TV, two tabs, a
	// player patch and a settings patch) never lose one of them.
	updateMu sync.Mutex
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

// EffectiveDebrid and EffectiveTorrentstream are the package's, for the code that holds the store
// through an interface.
func (s *Store) EffectiveDebrid(global *models.DebridSettings, p *ProfileSettings) *models.DebridSettings {
	return EffectiveDebrid(global, p)
}

func (s *Store) EffectiveTorrentstream(global *models.TorrentstreamSettings, p *ProfileSettings) *models.TorrentstreamSettings {
	return EffectiveTorrentstream(global, p)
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

// Update changes the profile's settings with change (given a copy of the stored ones) and saves
// them, as one step: two updates of the same store never interleave, so neither is lost. A change
// that returns an error saves nothing.
func (s *Store) Update(ctx context.Context, profileID int64, change func(*ProfileSettings) error) (*ProfileSettings, error) {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	cur, err := s.Get(ctx, profileID)
	if err != nil {
		return nil, err
	}
	if err := change(cur); err != nil {
		return nil, err
	}
	if err := s.Save(ctx, profileID, cur); err != nil {
		return nil, err
	}
	return cur.Clone(), nil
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
