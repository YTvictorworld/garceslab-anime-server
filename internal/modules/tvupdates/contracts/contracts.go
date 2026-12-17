// Package contracts is what the TV updates module offers the API and the rest of the server: the
// answers of the /api/v1/tv-updates routes (TypeScript prefix TVUpdates_, as before), the
// Service the handlers call and the Playback port the install check asks (refactor step S-09).
package contracts

import (
	"context"
	"encoding/json"
	"errors"
)

var (
	// ErrNotConfigured: no updater URL (404).
	ErrNotConfigured = errors.New("TV_UPDATER_NOT_CONFIGURED")
	// ErrUnreachable: the updater didn't answer, or not with JSON (502).
	ErrUnreachable = errors.New("TV_UPDATER_UNREACHABLE")
	// ErrInvalidSettings: a bad URL or token in a settings change (400).
	ErrInvalidSettings = errors.New("TV_UPDATER_INVALID_SETTINGS")
	// ErrSetByEnv: the setting comes from an environment variable and can't be
	// changed from the web (409).
	ErrSetByEnv = errors.New("TV_UPDATER_SET_BY_ENV")
)

// StatusResponse is GET /api/v1/tv-updates/status.
//
//   - not configured: {"configured": false}
//   - unreachable:    {"configured": true, "reachable": false, "error": "..."}
//   - ok:             {"configured": true, "reachable": true, "status": <updater GET /status>}
type StatusResponse struct {
	Configured bool `json:"configured"`
	// Reachable is omitted when the updater is not configured.
	Reachable *bool  `json:"reachable,omitempty"`
	Error     string `json:"error,omitempty"`
	// Status is the updater's GET /status JSON, passed through unchanged.
	Status json.RawMessage `json:"status,omitempty"`
}

// ActionResponse is POST /api/v1/tv-updates/install and /later: the updater's
// answer. OK is true when the updater answered 2xx and its JSON doesn't say
// "ok": false. Result is the updater's JSON, unchanged.
type ActionResponse struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result"`
}

// SettingsView is what clients see of the settings: never the token.
type SettingsView struct {
	// Configured is true when an updater URL is set (saved or from the environment).
	Configured bool `json:"configured"`
	// URL is the effective updater URL ("" when not set).
	URL string `json:"url"`
	// TokenConfigured is true when a token is set; the token itself is never returned.
	TokenConfigured bool `json:"tokenConfigured"`
	// URLFromEnv / TokenFromEnv: the value comes from SEANIME_TV_UPDATER_URL /
	// SEANIME_TV_UPDATER_TOKEN(_FILE) and can't be changed from the web.
	URLFromEnv   bool `json:"urlFromEnv"`
	TokenFromEnv bool `json:"tokenFromEnv"`
}

// SettingsPatch changes the saved settings. A nil field keeps its value; an
// empty string clears it.
type SettingsPatch struct {
	URL   *string `json:"url,omitempty"`
	Token *string `json:"token,omitempty"`
}

// ErrPlaybackActive is returned by POST /tv-updates/install while the TV may be
// playing something: installing closes the TV app.
var ErrPlaybackActive = errors.New("PLAYBACK_ACTIVE")

// Service holds the TV updater settings and talks to the updater.
type Service interface {
	// Configured reports whether an updater URL is set.
	Configured() bool
	// View returns the settings as clients see them (never the token).
	View() SettingsView
	// Update changes the saved settings.
	Update(p SettingsPatch) (SettingsView, error)
	// Status asks the updater for its status; it never returns an error.
	Status(ctx context.Context) StatusResponse
	// Install confirms the pending build; Later dismisses it.
	Install(ctx context.Context) (ActionResponse, error)
	Later(ctx context.Context) (ActionResponse, error)
}

// Playback says who may be watching, so an install (which closes the TV app) is refused
// meanwhile. internal/host passes it (the app's viewer sessions and playback lane).
type Playback interface {
	// TVViewer returns the name of a viewer session started from an LG webOS TV, if any
	// ("Guest" without a profile).
	TVViewer() (name string, ok bool)
	// ServerPlayback returns the owner of the playback that goes through the server, if any
	// ("Guest" without a profile): the server doesn't record which device holds it.
	ServerPlayback() (name string, ok bool)
}
