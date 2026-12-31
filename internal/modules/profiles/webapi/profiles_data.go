package webapi

// Garceslab Anime: the current profile's settings, and a profile's imports and export (plan
// §3.5, §3.7.3, §3.11). The custom lists and the activity, in the same web endpoint group, are
// the library module's (internal/modules/library/webapi/profiles_data.go). See ../HOOKS.md.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"seanime/internal/database/models"
	lists "seanime/internal/modules/library/contracts/lists"
	"seanime/internal/modules/profiles/application/importer"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/settings"
	"seanime/internal/shared/httpx"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

// MaxImportBodyBytes caps JSON imports.
const MaxImportBodyBytes = 32 << 20

func (h *Handler) registerProfileDataRoutes(v1 *echo.Group) {
	v1.GET("/profiles/me/settings", h.HandleGetMyProfileSettings)
	v1.PATCH("/profiles/me/settings", h.HandlePatchMyProfileSettings)
	v1.POST("/profiles/:id/import/anilist", h.HandleImportProfileAnilist)
	v1.POST("/profiles/:id/import/server-account", h.HandleImportProfileServerAccount)
	v1.POST("/profiles/:id/import/json", h.HandleImportProfileJSON)
	v1.GET("/profiles/:id/export", h.HandleExportProfile)
}

// targetProfile resolves :id for the import/export routes (any profile may manage
// any profile, plan §3.3).
func (h *Handler) targetProfile(c echo.Context) (*profiles.Profile, error) {
	if !h.runtimeOn() {
		return nil, h.profilesUnavailable(c)
	}
	id, err := profileIDParam(c)
	if err != nil {
		return nil, h.respondProfilesError(c, err)
	}
	p, err := h.svc.Get(c.Request().Context(), id)
	if err != nil {
		return nil, h.respondProfilesError(c, err)
	}
	if p.IsDeleted() {
		return nil, h.respondProfilesError(c, profiles.ErrDeleted)
	}
	return p, nil
}

// HandleGetMyProfileSettings
//
//	@summary returns the current profile's settings (its overrides and the effective settings).
//	@route /api/v1/profiles/me/settings [GET]
//	@returns webapi.ProfileSettingsResponse
func (h *Handler) HandleGetMyProfileSettings(c echo.Context) error {
	p, err := h.requireProfile(c)
	if p == nil {
		return err
	}
	return h.respondMyProfileSettings(c, p)
}

// ProfileSettingsResponse is the current profile's settings.
type ProfileSettingsResponse struct {
	Profile             *settings.ProfileSettings `json:"profile"`
	Effective           *models.Settings          `json:"effective"`
	MarkWatchingOnStart bool                      `json:"markWatchingOnStart"`
	CompletedAction     string                    `json:"completedAction"`
}

func (h *Handler) respondMyProfileSettings(c echo.Context, p *profiles.Profile) error {
	ctx := c.Request().Context()
	st, err := h.settings.Get(ctx, p.ID)
	if err != nil {
		return httpx.Error(c, err)
	}
	var global *models.Settings
	if h.ports.GlobalSettings != nil {
		global, _ = h.ports.GlobalSettings()
	}
	enabled, action := st.MarkWatching()
	return httpx.Data(c, &ProfileSettingsResponse{
		Profile:             st.ForClients(),
		Effective:           h.settings.Effective(global, st),
		MarkWatchingOnStart: enabled,
		CompletedAction:     action,
	})
}

// HandlePatchMyProfileSettings
//
//	@summary updates the current profile's settings. Only the fields sent change; null resets a field to the global value.
//	@desc Sections: library, anilist, torrentstream and debrid (#101: the streaming preferences), markWatchingOnStart, completedAction, player. Inside library, anilist, torrentstream and debrid only the keys sent change (null removes one); "section": null removes the whole section.
//	@route /api/v1/profiles/me/settings [PATCH]
//	@returns webapi.ProfileSettingsResponse
func (h *Handler) HandlePatchMyProfileSettings(c echo.Context) error {
	p, err := h.requireProfile(c)
	if p == nil {
		return err
	}
	body, err := io.ReadAll(io.LimitReader(c.Request().Body, settings.MaxPlayerPrefsBytes*2))
	if err != nil {
		return httpx.StatusError(c, http.StatusBadRequest, err)
	}
	var patch map[string]json.RawMessage
	if err := json.Unmarshal(body, &patch); err != nil {
		return httpx.StatusError(c, http.StatusBadRequest, fmt.Errorf("%w: %v", settings.ErrInvalidSetting, err))
	}
	for k := range patch {
		switch k {
		case "library", "anilist", "torrentstream", "debrid", "markWatchingOnStart", "completedAction", "player":
		default:
			return httpx.StatusError(c, http.StatusBadRequest, fmt.Errorf("%w: unknown field %q", settings.ErrInvalidSetting, k))
		}
	}
	_, err = h.settings.Update(c.Request().Context(), p.ID, func(cur *settings.ProfileSettings) error {
		next, err := mergeSettingsPatch(cur, patch)
		if err != nil {
			return err
		}
		*cur = *next
		return nil
	})
	if err != nil {
		return h.respondProfileSettingsError(c, err)
	}
	return h.respondMyProfileSettings(c, p)
}

// mergeSettingsPatch applies a settings patch to cur: the object sections (library, anilist,
// torrentstream, debrid) change key by key, the other fields as a whole; null removes.
func mergeSettingsPatch(cur *settings.ProfileSettings, patch map[string]json.RawMessage) (*settings.ProfileSettings, error) {
	curJSON, _ := json.Marshal(cur)
	var merged map[string]json.RawMessage
	_ = json.Unmarshal(curJSON, &merged)
	if merged == nil {
		merged = map[string]json.RawMessage{}
	}
	for k, v := range patch {
		if k == "player" {
			v = settings.WithoutPlayerBookkeeping(v)
		}
		if string(bytes.TrimSpace(v)) == "null" {
			delete(merged, k)
			continue
		}
		switch k {
		case "library", "anilist", "torrentstream", "debrid":
			var in map[string]json.RawMessage
			if err := json.Unmarshal(v, &in); err != nil || in == nil {
				return nil, fmt.Errorf("%w: %s must be an object", settings.ErrInvalidSetting, k)
			}
			var section map[string]json.RawMessage
			_ = json.Unmarshal(merged[k], &section)
			if section == nil {
				section = map[string]json.RawMessage{}
			}
			for sk, sv := range in {
				if string(bytes.TrimSpace(sv)) == "null" {
					delete(section, sk)
				} else {
					section[sk] = sv
				}
			}
			data, _ := json.Marshal(section)
			merged[k] = data
		default:
			merged[k] = v
		}
	}
	data, _ := json.Marshal(merged)
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var next settings.ProfileSettings
	if err := dec.Decode(&next); err != nil {
		return nil, fmt.Errorf("%w: %v", settings.ErrInvalidSetting, err)
	}
	return &next, nil
}

//----------------------------------------------------------------------------------------------------------------------
// Import / export (plan §3.5)

func importMode(s string) lists.ImportMode {
	if strings.EqualFold(strings.TrimSpace(s), string(lists.ImportReplace)) {
		return lists.ImportReplace
	}
	return lists.ImportMerge
}

func (h *Handler) respondImportError(c echo.Context, err error) error {
	switch {
	case errors.Is(err, lists.ErrInvalidUsername), errors.Is(err, lists.ErrInvalidFile), errors.Is(err, lists.ErrInvalidToken):
		return httpx.StatusError(c, http.StatusBadRequest, err)
	case errors.Is(err, lists.ErrListUnavailable), errors.Is(err, lists.ErrNothingToImport):
		return httpx.StatusError(c, http.StatusUnprocessableEntity, err)
	}
	return httpx.Error(c, err)
}

func (h *Handler) afterImport(c echo.Context, p *profiles.Profile) {
	h.auditProfileImport(c, p) // phase 4: profiles_audit.go
	ctx := profiles.WithProfile(context.WithoutCancel(c.Request().Context()), p)
	h.refreshCollection(ctx)
}

// HandleImportProfileAnilist
//
//	@summary imports an AniList anime list (and optionally the favourites) into a profile.
//	@desc Body: {"username": string} for a public list (anonymous), or {"token": string} for a private list: the token is used for this import only and is never stored or logged. Also "mode" (merge|replace) and "favourites" (default true).
//	@route /api/v1/profiles/{id}/import/anilist [POST]
//	@param id - int - true - "The profile ID"
//	@returns lists.ProfileImportResult
func (h *Handler) HandleImportProfileAnilist(c echo.Context) error {
	target, err := h.targetProfile(c)
	if target == nil {
		return err
	}
	var b struct {
		Username   string `json:"username"`
		Token      string `json:"token"`
		Mode       string `json:"mode"`
		Favourites *bool  `json:"favourites"`
	}
	if err := c.Bind(&b); err != nil {
		return httpx.StatusError(c, http.StatusBadRequest, err)
	}
	opts := lists.AnilistImportOptions{
		Username:   b.Username,
		Token:      b.Token,
		Mode:       importMode(b.Mode),
		Favourites: b.Favourites == nil || *b.Favourites,
	}
	if h.ports.ImportSources != nil {
		if src, ok := h.ports.ImportSources(); ok {
			opts.Sources = &src
		}
	}
	// The token lives only in this request (b and opts); it is never stored or logged.
	res, err := h.lists().For(target.ID).ImportAnilist(c.Request().Context(), opts)
	if b.Token != "" {
		c.Set(importAuditSourceKey, "Private AniList list (token)")
	}
	if err != nil {
		return h.respondImportError(c, err)
	}
	h.afterImport(c, target)
	return httpx.Data(c, res)
}

// HandleImportProfileServerAccount
//
//	@summary imports the server's existing AniList account list (its cached collection or its public list) into a profile.
//	@desc The account's token is never used. After the import the token can be removed (plan: one-time migration).
//	@route /api/v1/profiles/{id}/import/server-account [POST]
//	@param id - int - true - "The profile ID"
//	@returns lists.ProfileImportResult
func (h *Handler) HandleImportProfileServerAccount(c echo.Context) error {
	target, err := h.targetProfile(c)
	if target == nil {
		return err
	}
	var b struct {
		Mode string `json:"mode"`
	}
	_ = c.Bind(&b)
	if h.ports.ServerAccountCollection == nil {
		return h.respondImportError(c, errProfilesUnavailable)
	}
	col, source, err := h.ports.ServerAccountCollection(c.Request().Context())
	if err != nil {
		return h.respondImportError(c, err)
	}
	res, err := h.lists().For(target.ID).ImportCollection(c.Request().Context(), col, importMode(b.Mode), source)
	if err != nil {
		return h.respondImportError(c, err)
	}
	h.afterImport(c, target)
	return httpx.Data(c, res)
}

// HandleImportProfileJSON
//
//	@summary imports a profile export (or an AniList-shaped anime collection) into a profile.
//	@desc Body: {"mode": "merge"|"replace", "data": <export JSON>}.
//	@route /api/v1/profiles/{id}/import/json [POST]
//	@param id - int - true - "The profile ID"
//	@returns lists.ProfileImportResult
func (h *Handler) HandleImportProfileJSON(c echo.Context) error {
	target, err := h.targetProfile(c)
	if target == nil {
		return err
	}
	body, err := io.ReadAll(io.LimitReader(c.Request().Body, MaxImportBodyBytes+1))
	if err != nil {
		return httpx.StatusError(c, http.StatusBadRequest, err)
	}
	if len(body) > MaxImportBodyBytes {
		return httpx.StatusError(c, http.StatusRequestEntityTooLarge, fmt.Errorf("%w: file too large", lists.ErrInvalidFile))
	}
	var b struct {
		Mode string          `json:"mode"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &b); err != nil || len(b.Data) == 0 {
		return httpx.StatusError(c, http.StatusBadRequest, fmt.Errorf("%w: expected {\"mode\", \"data\"}", lists.ErrInvalidFile))
	}
	res, err := importer.ImportJSON(c.Request().Context(), h.lists().For(target.ID), b.Data, importMode(b.Mode))
	if err != nil {
		return h.respondImportError(c, err)
	}
	h.afterImport(c, target)
	return httpx.Data(c, res)
}

// HandleExportProfile
//
//	@summary exports everything a profile owns as JSON (lists, custom lists, favourites, history, settings, activity).
//	@route /api/v1/profiles/{id}/export [GET]
//	@param id - int - true - "The profile ID"
//	@returns importer.ProfileExport
func (h *Handler) HandleExportProfile(c echo.Context) error {
	target, err := h.targetProfile(c)
	if target == nil {
		return err
	}
	exp, err := importer.BuildExport(c.Request().Context(), h.settings, h.lists().For(target.ID), target, time.Now())
	if err != nil {
		return httpx.Error(c, err)
	}
	h.svc.RecordAudit(c.Request().Context(), target, profiles.AuditExport, "") // phase 4
	if c.QueryParam("download") == "true" {
		c.Response().Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="garceslab-anime-profile-%d.json"`, target.ID))
	}
	return httpx.Data(c, exp)
}
