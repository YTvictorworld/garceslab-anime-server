package core

// Garceslab Anime (refactor step S-12): what the profiles module (internal/modules/profiles)
// gives the legacy code. internal/host opens profiles.db, builds the module and hands its parts
// to NewApp through ConfigOptions.OpenProfiles; the player glue in profiles.go uses them until
// the playback module (S-15).

import (
	"context"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/events"
	catalogcontracts "seanime/internal/modules/catalog/contracts"
	"seanime/internal/modules/catalog/contracts/anime"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"
	"seanime/internal/modules/profiles/contracts/settings"
	"seanime/internal/shared/sqlitex"

	"github.com/rs/zerolog"
)

// OpenProfilesFunc opens profiles.db in dataDir ("" for an in-memory one) and builds the
// profiles module on it, with the app's websocket event manager.
// database is the app database (seanime.db), already open: profiles.db's migrations read the
// server's viewer settings from it (#101).
type OpenProfilesFunc func(dataDir string, database *db.Database, ws events.WSEventManagerInterface, logger *zerolog.Logger) (*ProfilesParts, error)

// ProfilesParts are the profiles module's pieces the legacy code uses.
type ProfilesParts struct {
	// Service is the profile manager.
	Service profiles.Service
	// DB is profiles.db: the library module's per-profile lists and history and the shared
	// metadata snapshots live in it too.
	DB *sqlitex.DB
	// Snapshots is the catalog's metadata snapshots table in profiles.db (media_snapshots), for
	// the shared metadata service (refactor step S-19 (c)).
	Snapshots catalogcontracts.MediaSnapshots
	// Lane is the single relayed playback lane; Tags maps websocket connections to profiles;
	// Viewers are the viewer sessions of phase 2.
	Lane    profiles.PlaybackLane
	Tags    profiles.ConnectionTags
	Viewers sessions.Registry
	// Settings is the per-profile settings store.
	Settings ProfileSettingsStore
	// ProfileWS returns an event manager whose broadcasts reach only one profile's devices;
	// LaneWS is the server-side players' one (the lane owner's devices).
	ProfileWS func(profileID int64) events.WSEventManagerInterface
	LaneWS    events.WSEventManagerInterface
	// Module is the module itself, for internal/host (it mounts its routes).
	Module any
	// Close closes profiles.db (at the app's cleanup).
	Close func() error
}

// ProfileSettingsStore is what the legacy code uses of the per-profile settings store (the
// profiles module's infrastructure/settings): the overrides of the global settings, the player
// preferences, the theme and the torrent auto-select of each profile.
type ProfileSettingsStore interface {
	Get(ctx context.Context, profileID int64) (*settings.ProfileSettings, error)
	Save(ctx context.Context, profileID int64, v *settings.ProfileSettings) error
	Forget(profileID int64)
	PlayerPrefs(ctx context.Context, profileID int64) (*settings.PlayerPrefs, error)
	Theme(ctx context.Context, profileID int64) (*models.Theme, bool, error)
	SaveTheme(ctx context.Context, profileID int64, t *models.Theme) error
	AutoSelect(ctx context.Context, profileID int64) (*anime.AutoSelectProfile, bool, error)
	SaveAutoSelect(ctx context.Context, profileID int64, p *anime.AutoSelectProfile) error
	DeleteAutoSelect(ctx context.Context, profileID int64) error
	// Effective returns global with the profile's overrides; Split takes the per-profile fields
	// out of a full settings body (see the store's package).
	Effective(global *models.Settings, p *settings.ProfileSettings) *models.Settings
	Split(prevGlobal, next *models.Settings, current *settings.ProfileSettings) *settings.ProfileSettings
	// EffectiveDebrid and EffectiveTorrentstream return the debrid and torrent streaming settings
	// with the profile's streaming preferences (#101).
	EffectiveDebrid(global *models.DebridSettings, p *settings.ProfileSettings) *models.DebridSettings
	EffectiveTorrentstream(global *models.TorrentstreamSettings, p *settings.ProfileSettings) *models.TorrentstreamSettings
	// ApplyDebridBody and ApplyTorrentstreamBody take the profile's preferences out of a full
	// settings body (profileID 0: they may not change, profiles.ErrProfileRequired).
	ApplyDebridBody(ctx context.Context, profileID int64, prev, next *models.DebridSettings) error
	ApplyTorrentstreamBody(ctx context.Context, profileID int64, prev, next *models.TorrentstreamSettings) error
}
