// Package webapi holds the TV updates module's HTTP handlers. module.go mounts them under /api/v1
// (Routes), with the same middleware as the legacy routes.
package webapi

// Garceslab Anime: proxy to an optional, self-hosted TV app updater
// (internal/modules/tvupdates, docs/features/tv-updates.md). The TV app and the web interface
// ask this server; only the server knows the updater's URL and token.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	tvupdates "seanime/internal/modules/tvupdates/contracts"
	"seanime/internal/shared/httpx"

	"github.com/labstack/echo/v4"
)

// Handler serves the module's endpoints.
type Handler struct {
	service  tvupdates.Service
	playback tvupdates.Playback
}

// errUnavailable answers a settings change when the handler has no service.
var errUnavailable = errors.New("TV updates are not available on this server")

// NewHandler returns the handlers of the module. service may be nil: the endpoints answer as for a
// service without settings ("not configured"), and a settings change is "not available". playback may be nil (no playback signal: an install is never
// refused). A typed nil (a nil pointer in the interface) counts as nil.
func NewHandler(service tvupdates.Service, playback tvupdates.Playback) *Handler {
	h := &Handler{}
	if !isNil(service) {
		h.service = service
	}
	if !isNil(playback) {
		h.playback = playback
	}
	return h
}

// isNil reports whether v is nil or an interface holding a nil pointer, map, func, chan or slice.
func isNil(v any) bool {
	if v == nil {
		return true
	}
	switch rv := reflect.ValueOf(v); rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Func, reflect.Chan, reflect.Slice, reflect.Interface:
		return rv.IsNil()
	}
	return false
}

// Routes adds the module's routes to the /api/v1 group.
func (h *Handler) Routes(v1 *echo.Group) {
	v1.GET("/tv-updates/status", h.HandleGetTvUpdatesStatus)
	v1.POST("/tv-updates/install", h.HandleInstallTvUpdate)
	v1.POST("/tv-updates/later", h.HandleDismissTvUpdate)
	v1.GET("/tv-updates/settings", h.HandleGetTvUpdatesSettings)
	v1.PATCH("/tv-updates/settings", h.HandleSaveTvUpdatesSettings)
}

func (h *Handler) tvUpdates() tvupdates.Service {
	return h.service
}

// HandleGetTvUpdatesStatus
//
//	@summary returns the TV app update status from the optional TV updater.
//	@desc Not configured: {"configured": false} (clients hide all update UI).
//	@desc Configured but the updater doesn't answer within 3 s: {"configured": true, "reachable": false, "error": "..."}.
//	@desc Otherwise: {"configured": true, "reachable": true, "status": <the updater's GET /status, unchanged>}.
//	@route /api/v1/tv-updates/status [GET]
//	@returns tvupdates.StatusResponse
func (h *Handler) HandleGetTvUpdatesStatus(c echo.Context) error {
	svc := h.tvUpdates()
	if svc == nil {
		return httpx.Data(c, tvupdates.StatusResponse{Configured: false})
	}
	return httpx.Data(c, svc.Status(c.Request().Context()))
}

// HandleInstallTvUpdate
//
//	@summary confirms the installation of the pending TV app build.
//	@desc Forwards to the updater's POST /install with the server-side token and returns {"ok", "result": <the updater's JSON>}.
//	@desc The updater queues the install (it waits for the TV if it is off) and the TV app closes while it installs.
//	@desc 409 PLAYBACK_ACTIVE while a viewer session runs on an LG TV or a playback goes through the server.
//	@desc 404 TV_UPDATER_NOT_CONFIGURED without an updater URL; 502 TV_UPDATER_UNREACHABLE when the updater doesn't answer.
//	@route /api/v1/tv-updates/install [POST]
//	@returns tvupdates.ActionResponse
func (h *Handler) HandleInstallTvUpdate(c echo.Context) error {
	svc := h.tvUpdates()
	if svc == nil || !svc.Configured() {
		return httpx.StatusError(c, http.StatusNotFound, tvupdates.ErrNotConfigured)
	}
	if err := h.tvPlaybackActive(); err != nil {
		return httpx.StatusError(c, http.StatusConflict, err)
	}
	return h.tvUpdateAction(c, svc.Install)
}

// HandleDismissTvUpdate
//
//	@summary dismisses the pending TV app build ("Later").
//	@desc Forwards to the updater's POST /later with the server-side token and returns {"ok", "result": <the updater's JSON>}.
//	@desc The updater offers the next build when one comes out. It also cancels an install waiting for the TV.
//	@route /api/v1/tv-updates/later [POST]
//	@returns tvupdates.ActionResponse
func (h *Handler) HandleDismissTvUpdate(c echo.Context) error {
	svc := h.tvUpdates()
	if svc == nil {
		return httpx.StatusError(c, http.StatusNotFound, tvupdates.ErrNotConfigured)
	}
	return h.tvUpdateAction(c, svc.Later)
}

func (h *Handler) tvUpdateAction(c echo.Context, f func(ctx context.Context) (tvupdates.ActionResponse, error)) error {
	res, err := f(c.Request().Context())
	switch {
	case errors.Is(err, tvupdates.ErrNotConfigured):
		return httpx.StatusError(c, http.StatusNotFound, err)
	case errors.Is(err, tvupdates.ErrUnreachable):
		return httpx.StatusError(c, http.StatusBadGateway, err)
	case err != nil:
		return httpx.Error(c, err)
	}
	return httpx.Data(c, res)
}

// HandleGetTvUpdatesSettings
//
//	@summary returns the TV updater settings, without the token.
//	@desc "tokenConfigured" says whether a token is set; the token itself is never returned.
//	@desc "urlFromEnv" / "tokenFromEnv": set by SEANIME_TV_UPDATER_URL / SEANIME_TV_UPDATER_TOKEN, read-only in the web.
//	@route /api/v1/tv-updates/settings [GET]
//	@returns tvupdates.SettingsView
func (h *Handler) HandleGetTvUpdatesSettings(c echo.Context) error {
	svc := h.tvUpdates()
	if svc == nil {
		// As a service without settings: nothing configured.
		return httpx.Data(c, tvupdates.SettingsView{})
	}
	return httpx.Data(c, svc.View())
}

// HandleSaveTvUpdatesSettings
//
//	@summary saves the TV updater URL and/or token.
//	@desc An omitted field keeps its value; an empty string clears it. The token is stored on the server only.
//	@desc 400 TV_UPDATER_INVALID_SETTINGS for a bad URL; 409 TV_UPDATER_SET_BY_ENV when the value comes from an environment variable.
//	@route /api/v1/tv-updates/settings [PATCH]
//	@returns tvupdates.SettingsView
func (h *Handler) HandleSaveTvUpdatesSettings(c echo.Context) error {
	type body struct {
		URL   *string `json:"url"`
		Token *string `json:"token"`
	}
	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.StatusError(c, http.StatusBadRequest, errors.New("invalid request body"))
	}
	svc := h.tvUpdates()
	if svc == nil {
		return httpx.StatusError(c, http.StatusServiceUnavailable, errUnavailable)
	}
	view, err := svc.Update(tvupdates.SettingsPatch{URL: b.URL, Token: b.Token})
	switch {
	case errors.Is(err, tvupdates.ErrInvalidSettings):
		return httpx.StatusError(c, http.StatusBadRequest, err)
	case errors.Is(err, tvupdates.ErrSetByEnv):
		return httpx.StatusError(c, http.StatusConflict, err)
	case err != nil:
		return httpx.Error(c, err)
	}
	return httpx.Data(c, view)
}

// tvPlaybackActive fails with PLAYBACK_ACTIVE when the TV may be playing:
//   - a viewer session (direct play, phase 2) started from an LG webOS TV, or
//   - the relayed playback lane is in use: the server doesn't record which
//     device holds it, so any playback through the server counts.
//
// Without profiles there are no viewer sessions or lane, so the server has no
// signal and doesn't refuse (docs/features/tv-updates.md).
func (h *Handler) tvPlaybackActive() error {
	if h.playback == nil {
		return nil
	}
	if name, ok := h.playback.TVViewer(); ok {
		return fmt.Errorf("%w: %s is watching on the TV", tvupdates.ErrPlaybackActive, name)
	}
	if name, ok := h.playback.ServerPlayback(); ok {
		return fmt.Errorf("%w: %s is watching through the server", tvupdates.ErrPlaybackActive, name)
	}
	return nil
}
