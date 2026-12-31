package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"seanime/internal/database/models"
	"seanime/internal/modules/catalog/contracts/anilist"
	lists "seanime/internal/modules/library/contracts/lists"
	"seanime/internal/modules/profiles/application/avatars"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"
	"seanime/internal/modules/profiles/contracts/settings"
	"seanime/internal/shared/httpx"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"
)

// SettingsStore is what the profile endpoints use of the per-profile settings store (the
// module's infrastructure/settings).
type SettingsStore interface {
	Get(ctx context.Context, profileID int64) (*settings.ProfileSettings, error)
	Save(ctx context.Context, profileID int64, v *settings.ProfileSettings) error
	// Update changes and saves a profile's settings as one step (no lost update, #101).
	Update(ctx context.Context, profileID int64, change func(*settings.ProfileSettings) error) (*settings.ProfileSettings, error)
	Forget(profileID int64)
	PlayerPrefs(ctx context.Context, profileID int64) (*settings.PlayerPrefs, error)
	PatchPlayerPrefs(ctx context.Context, profileID int64, patch settings.PlayerPrefsPatch) (*settings.PlayerPrefs, error)
	Effective(global *models.Settings, p *settings.ProfileSettings) *models.Settings
	// The theme and auto-select JSON as stored (the profile export).
	RawTheme(ctx context.Context, profileID int64) json.RawMessage
	RawAutoSelect(ctx context.Context, profileID int64) json.RawMessage
}

// Ports are what the profile endpoints need from the rest of the server. internal/host fills
// them from the legacy core.App (they move with their owners: the collection and the server's
// AniList account in S-15/S-19).
type Ports struct {
	// Lists returns the per-profile lists (the library module's, built by core.NewApp; nil: the
	// server has no profiles runtime and the per-profile routes answer 503).
	Lists func() lists.Lists
	// RefreshCollection refreshes the anime collection of the profile in ctx (after an import).
	RefreshCollection func(ctx context.Context)
	// ServerAccountCollection returns the list of the server's AniList account and its source
	// (the one-time import), or lists.ErrNothingToImport.
	ServerAccountCollection func(ctx context.Context) (*anilist.AnimeCollection, string, error)
	// GlobalSettings returns the global settings (the base of a profile's effective settings).
	GlobalSettings func() (*models.Settings, error)
	// ClientID returns the request's verified client id; ClientPlatform its platform (the legacy
	// client identity middleware sets both).
	ClientID       func(c echo.Context) string
	ClientPlatform func(c echo.Context) string
	// TrustedHTTPS reports whether the request reached the server over trusted HTTPS (the
	// profile cookie's Secure flag).
	TrustedHTTPS func(r *http.Request) bool
	// ViewerDefaults returns the server's values of the per-profile settings, which a new profile
	// starts with (#101; nil: none, the fields follow the server's values).
	ViewerDefaults func() *settings.ProfileSettings
	// ImportSources replaces the AniList readers of the AniList import in tests (nil, or false:
	// the real ones).
	ImportSources func() (lists.AnilistSources, bool)
}

// Deps are the profiles module's parts the endpoints use.
type Deps struct {
	Service  profiles.Service
	Lane     profiles.PlaybackLane
	Viewers  sessions.Registry
	Tags     profiles.ConnectionTags
	Settings SettingsStore
	Avatars  *avatars.Catalog
	Ports    Ports
}

// Handler serves the profile endpoints.
type Handler struct {
	svc      profiles.Service
	lane     profiles.PlaybackLane
	viewers  sessions.Registry
	tags     profiles.ConnectionTags
	settings SettingsStore
	avatars  *avatars.Catalog
	ports    Ports
	now      func() time.Time
}

// NewHandler builds the handler.
func NewHandler(deps Deps) *Handler {
	return &Handler{
		svc: deps.Service, lane: deps.Lane, viewers: deps.Viewers, tags: deps.Tags,
		settings: deps.Settings, avatars: deps.Avatars, ports: deps.Ports, now: time.Now,
	}
}

// SetPorts sets what the endpoints need from the rest of the server (internal/host, once the
// legacy core.App exists).
func (h *Handler) SetPorts(p Ports) { h.ports = p }

// Routes adds the profile routes to the /api/v1 group.
func (h *Handler) Routes(v1 *echo.Group) {
	v1.GET("/avatars", h.HandleGetAvatarCatalog)

	v1.GET("/profiles", h.HandleGetProfiles)
	v1.POST("/profiles", h.HandleCreateProfile)
	v1.GET("/profiles/audit", h.HandleGetProfileAudit)
	v1.POST("/profiles/logout", h.HandleProfileLogout)
	v1.PATCH("/profiles/:id", h.HandleUpdateProfile)
	v1.DELETE("/profiles/:id", h.HandleDeleteProfile)
	v1.POST("/profiles/:id/restore", h.HandleRestoreProfile)
	v1.PUT("/profiles/:id/pin", h.HandleSetProfilePin)
	v1.POST("/profiles/:id/select", h.HandleSelectProfile)

	h.registerProfileDataRoutes(v1)
	h.registerProfilePlayerRoutes(v1) // phase 4: profiles_player.go
	h.registerProfileViewerRoutes(v1) // phase 2: profiles_viewers.go
}

// RootRoutes adds the avatar images, served outside /api (no server password) so <img> tags
// work on every client.
func (h *Handler) RootRoutes(e *echo.Echo) {
	e.GET(avatars.URLPrefix+":file", h.HandleGetProfileAvatarFile)
	e.HEAD(avatars.URLPrefix+":file", h.HandleGetProfileAvatarFile)
}

// runtimeOn reports whether the server has the per-profile lists (the profiles runtime of
// core.App): the per-profile routes answer 503 without them, as before.
func (h *Handler) runtimeOn() bool {
	return h.ports.Lists != nil && h.ports.Lists() != nil
}

func (h *Handler) lists() lists.Lists { return h.ports.Lists() }

func (h *Handler) clientID(c echo.Context) string {
	if h.ports.ClientID == nil {
		return ""
	}
	return h.ports.ClientID(c)
}

func (h *Handler) clientPlatform(c echo.Context) string {
	if h.ports.ClientPlatform == nil {
		return ""
	}
	return h.ports.ClientPlatform(c)
}

func (h *Handler) trustedHTTPS(r *http.Request) bool {
	return h.ports.TrustedHTTPS != nil && h.ports.TrustedHTTPS(r)
}

func (h *Handler) refreshCollection(ctx context.Context) {
	if h.ports.RefreshCollection != nil {
		h.ports.RefreshCollection(ctx)
	}
}

func (h *Handler) respondProfilesError(c echo.Context, err error) error {
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, profiles.ErrNotFound):
		code = http.StatusNotFound
	case errors.Is(err, profiles.ErrNameTaken), errors.Is(err, profiles.ErrDeleted), errors.Is(err, profiles.ErrNotDeleted):
		code = http.StatusConflict
	case errors.Is(err, profiles.ErrInvalidName), errors.Is(err, profiles.ErrInvalidAvatar),
		errors.Is(err, profiles.ErrInvalidColor), errors.Is(err, profiles.ErrInvalidField),
		errors.Is(err, profiles.ErrInvalidPin), errors.Is(err, profiles.ErrNoClientID):
		code = http.StatusBadRequest
	case errors.Is(err, profiles.ErrPinRequired), errors.Is(err, profiles.ErrWrongPin),
		errors.Is(err, profiles.ErrNotYours), errors.Is(err, profiles.ErrProfileRequired):
		// 403, not 401: the web client treats 401 as "server password needed".
		code = http.StatusForbidden
	case errors.Is(err, profiles.ErrPinLocked):
		code = http.StatusTooManyRequests
		var locked *profiles.PinLockedError
		if errors.As(err, &locked) {
			if secs := locked.Until - h.now().Unix(); secs > 0 {
				c.Response().Header().Set("Retry-After", strconv.FormatInt(secs, 10))
			}
		}
	}
	return httpx.StatusError(c, code, err)
}

func profileIDParam(c echo.Context) (int64, error) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, profiles.ErrNotFound
	}
	return id, nil
}

// errProfilesUnavailable is the answer when the server has no profiles (runtime).
var errProfilesUnavailable = errors.New("profiles are not available")

func (h *Handler) profilesUnavailable(c echo.Context) error {
	return httpx.StatusError(c, http.StatusServiceUnavailable, errProfilesUnavailable)
}

// requireProfile returns the request's profile or writes 401 PROFILE_REQUIRED.
func (h *Handler) requireProfile(c echo.Context) (*profiles.Profile, error) {
	if !h.runtimeOn() {
		return nil, h.profilesUnavailable(c)
	}
	p := profiles.FromContext(c.Request().Context())
	if p == nil {
		return nil, httpx.StatusError(c, http.StatusUnauthorized, profiles.ErrProfileRequired)
	}
	return p, nil
}

func (h *Handler) respondProfileSettingsError(c echo.Context, err error) error {
	if errors.Is(err, settings.ErrInvalidSetting) {
		return httpx.StatusError(c, http.StatusBadRequest, err)
	}
	return httpx.Error(c, err)
}
