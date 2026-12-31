package webapi

import (
	"context"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/modules/catalog/contracts/anime"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/settings"

	"github.com/labstack/echo/v4"
)

// HooksApp is what the profile hooks read from the legacy app (core.App); internal/host passes an
// adapter (internal/host/legacyapp).
type HooksApp interface {
	// HasProfilesRuntime reports whether the app has the profiles runtime (none in offline mode
	// and without profiles): without it the hooks do nothing and the global values apply.
	HasProfilesRuntime() bool
	// Database is the app database (the global auto-select profile).
	Database() *db.Database
}

// HookSettingsStore is what the hooks use of the per-profile settings store (the module's).
type HookSettingsStore interface {
	Get(ctx context.Context, profileID int64) (*settings.ProfileSettings, error)
	Save(ctx context.Context, profileID int64, v *settings.ProfileSettings) error
	Update(ctx context.Context, profileID int64, change func(*settings.ProfileSettings) error) (*settings.ProfileSettings, error)
	// ApplySettingsBody takes the per-profile fields out of a full settings body (#101).
	ApplySettingsBody(ctx context.Context, profileID int64, prev, next *models.Settings) error
	Theme(ctx context.Context, profileID int64) (*models.Theme, bool, error)
	SaveTheme(ctx context.Context, profileID int64, t *models.Theme) error
	AutoSelect(ctx context.Context, profileID int64) (*anime.AutoSelectProfile, bool, error)
	SaveAutoSelect(ctx context.Context, profileID int64, p *anime.AutoSelectProfile) error
	DeleteAutoSelect(ctx context.Context, profileID int64) error
}

// HooksDeps are what the hooks need.
type HooksDeps struct {
	App HooksApp
	// Settings and Tags are the module's per-profile settings store and websocket tags (nil
	// without profiles: the hooks then do nothing).
	Settings HookSettingsStore
	Tags     profiles.ConnectionTags
	// Status builds the server status of a request (the system module's), which a per-profile
	// settings change answers with.
	Status func(c echo.Context) any
}

// Hooks are the per-profile parts of the global routes (profiles_hooks.go): the websocket's
// profile tag, a profile's own settings fields, theme and torrent auto-select. Each method does
// nothing (false) without the profiles runtime or a profile on the request.
type Hooks struct {
	App      HooksApp
	settings HookSettingsStore
	tags     profiles.ConnectionTags
	status   func(c echo.Context) any
}

// NewHooks builds the hooks.
func NewHooks(deps HooksDeps) *Hooks {
	status := deps.Status
	if status == nil {
		status = func(echo.Context) any { return nil }
	}
	return &Hooks{App: deps.App, settings: deps.Settings, tags: deps.Tags, status: status}
}
