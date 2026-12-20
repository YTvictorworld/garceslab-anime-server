package handlers

// Refactor step S-19 (b): the bridges between the modules' routes and the legacy handlers that
// haven't moved yet. internal/host passes them as the modules' ports, and passes the legacy
// handlers what they need from the modules (ModuleRoutes); each one goes away when the code it
// calls moves into its module.

import (
	"net/http"
	"seanime/internal/modules/catalog/contracts/anime"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/database/models"
	entries "seanime/internal/library/entries"
	"seanime/internal/releases/localfile"

	"github.com/labstack/echo/v4"
)

// Security is what the legacy handlers and the route setup use of the security module (its
// server-wide middleware and its checks); internal/host passes the module's checks
// (ModuleRoutes.Security).
type Security interface {
	// The server-wide middleware, in the order the route setup uses them.
	TrustedLocalRequestMiddleware(next echo.HandlerFunc) echo.HandlerFunc
	CORS() echo.MiddlewareFunc
	ClientIdentityMiddleware(next echo.HandlerFunc) echo.HandlerFunc
	OptionalAuthMiddleware(next echo.HandlerFunc) echo.HandlerFunc
	FeaturesMiddleware(next echo.HandlerFunc) echo.HandlerFunc

	// The checks of the legacy routes.
	GuardStrictLocalOnlyAction(c echo.Context) error
	GuardStrictFilesystemPath(c echo.Context, path string) error
	GuardStrictSettingsMutation(c echo.Context, prev *models.Settings, nextLibrary *models.LibrarySettings, nextManga *models.MangaSettings) error
	GuardStrictMediastreamRootMutation(c echo.Context, prev *models.MediastreamSettings, next *models.MediastreamSettings) error
	GuardStrictTorrentstreamRootMutation(c echo.Context, prev *models.TorrentstreamSettings, next *models.TorrentstreamSettings) error
	GuardPrivilegedSettingsMutation(c echo.Context, prev *models.Settings, nextMedia *models.MediaPlayerSettings, nextTorrent *models.TorrentSettings) error
	GuardPrivilegedMediastreamSettingsMutation(c echo.Context, prev *models.MediastreamSettings, next *models.MediastreamSettings) error
	GuardPrivilegedMediastream(c echo.Context, settings *models.MediastreamSettings) error
	GuardPrivilegedLocalExecution(c echo.Context) error
	GuardMediaConsumption(c echo.Context) error
	CanConsumeMedia(r *http.Request) bool
	RequestClientIDOr(c echo.Context, claimed string) string
}

// The legacy handlers' names for the security module's checks.

func (h *Handler) guardStrictLocalOnlyAction(c echo.Context) error {
	return h.security.GuardStrictLocalOnlyAction(c)
}

func (h *Handler) guardStrictFilesystemPath(c echo.Context, path string) error {
	return h.security.GuardStrictFilesystemPath(c, path)
}

func (h *Handler) guardStrictSettingsMutation(c echo.Context, prev *models.Settings, nextLibrary *models.LibrarySettings, nextManga *models.MangaSettings) error {
	return h.security.GuardStrictSettingsMutation(c, prev, nextLibrary, nextManga)
}

func (h *Handler) guardStrictMediastreamRootMutation(c echo.Context, prev *models.MediastreamSettings, next *models.MediastreamSettings) error {
	return h.security.GuardStrictMediastreamRootMutation(c, prev, next)
}

func (h *Handler) guardStrictTorrentstreamRootMutation(c echo.Context, prev *models.TorrentstreamSettings, next *models.TorrentstreamSettings) error {
	return h.security.GuardStrictTorrentstreamRootMutation(c, prev, next)
}

func (h *Handler) guardPrivilegedSettingsMutation(c echo.Context, prev *models.Settings, nextMedia *models.MediaPlayerSettings, nextTorrent *models.TorrentSettings) error {
	return h.security.GuardPrivilegedSettingsMutation(c, prev, nextMedia, nextTorrent)
}

func (h *Handler) guardPrivilegedMediastreamSettingsMutation(c echo.Context, prev *models.MediastreamSettings, next *models.MediastreamSettings) error {
	return h.security.GuardPrivilegedMediastreamSettingsMutation(c, prev, next)
}

func (h *Handler) guardPrivilegedMediastream(c echo.Context, settings *models.MediastreamSettings) error {
	return h.security.GuardPrivilegedMediastream(c, settings)
}

func (h *Handler) guardPrivilegedLocalExecution(c echo.Context) error {
	return h.security.GuardPrivilegedLocalExecution(c)
}

func (h *Handler) guardMediaConsumption(c echo.Context) error {
	return h.security.GuardMediaConsumption(c)
}

func (h *Handler) getRequestClientId(c echo.Context, claimed string) string {
	return h.security.RequestClientIDOr(c, claimed)
}

// ProfileHooks are what the legacy handlers use of the profiles module's hooks (the torrent
// auto-select of the request's profile); internal/host passes them (ModuleRoutes.ProfileHooks).
type ProfileHooks interface {
	ProfileAutoSelect(c echo.Context) (bool, *anime.AutoSelectProfile, error)
	SaveProfileAutoSelect(c echo.Context, p *anime.AutoSelectProfile) (bool, *anime.AutoSelectProfile, error)
	DeleteProfileAutoSelect(c echo.Context) (bool, error)
}

func (h *Handler) profileAutoSelect(c echo.Context) (bool, *anime.AutoSelectProfile, error) {
	return h.profileHooks.ProfileAutoSelect(c)
}

func (h *Handler) saveProfileAutoSelect(c echo.Context, p *anime.AutoSelectProfile) (bool, *anime.AutoSelectProfile, error) {
	return h.profileHooks.SaveProfileAutoSelect(c, p)
}

func (h *Handler) deleteProfileAutoSelect(c echo.Context) (bool, error) {
	return h.profileHooks.DeleteProfileAutoSelect(c)
}

// requestProfileID is the profile of the request (0 without one). Used as the key of the
// per-profile package caches.
func requestProfileID(c echo.Context) int64 {
	return profiles.IDFromContext(c.Request().Context())
}

// Catalog is what the legacy handlers use of the catalog module's routes (the anime episode
// collection of the playlist routes); internal/host passes them (ModuleRoutes.Catalog).
type Catalog interface {
	AnimeEpisodeCollection(c echo.Context, mediaID int) (*entries.EpisodeCollection, error)
}

func (h *Handler) getAnimeEpisodeCollection(c echo.Context, mediaID int) (*entries.EpisodeCollection, error) {
	return h.catalog.AnimeEpisodeCollection(c, mediaID)
}

// Library is what the legacy handlers use of the library module's routes (the anime entry of the
// playlist routes); internal/host passes them (ModuleRoutes.Library).
type Library interface {
	AnimeEntry(c echo.Context, lfs []*localfile.LocalFile, mediaID int) (*entries.Entry, error)
}

func (h *Handler) getAnimeEntry(c echo.Context, lfs []*localfile.LocalFile, mediaID int) (*entries.Entry, error) {
	return h.library.AnimeEntry(c, lfs, mediaID)
}
