package webapi

// Garceslab Anime: local profiles endpoints (plan §3.11). See ../HOOKS.md.

import (
	"context"
	"net/http"
	"seanime/internal/modules/profiles/application/avatars"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/settings"
	"seanime/internal/shared/httpx"
	"strconv"

	"github.com/labstack/echo/v4"
)

// HandleGetAvatarCatalog
//
//	@summary returns the bundled profile avatar catalog.
//	@route /api/v1/avatars [GET]
//	@returns []avatars.Avatar
func (h *Handler) HandleGetAvatarCatalog(c echo.Context) error {
	return httpx.Data(c, h.avatars.All())
}

// HandleGetProfileAvatarFile serves a bundled avatar image. Public (no server
// password), like the embedded web assets, so <img> tags work on every client.
func (h *Handler) HandleGetProfileAvatarFile(c echo.Context) error {
	data, contentType, err := avatars.ReadFile(c.Param("file"))
	if err != nil {
		return c.NoContent(http.StatusNotFound)
	}
	hdr := c.Response().Header()
	hdr.Set("Cache-Control", "public, max-age=86400")
	hdr.Set("Cross-Origin-Resource-Policy", "cross-origin")
	hdr.Set("X-Content-Type-Options", "nosniff")
	// SVGs are images only: no scripts even if opened directly.
	hdr.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	return c.Blob(http.StatusOK, contentType, data)
}

// HandleGetProfiles
//
//	@summary returns the profiles for the "Who's watching?" screen.
//	@desc Pass ?deleted=true to include the profiles in the trash (restorable for 30 days).
//	@route /api/v1/profiles [GET]
//	@returns []profiles.Profile
func (h *Handler) HandleGetProfiles(c echo.Context) error {
	if h.svc == nil {
		return h.profilesUnavailable(c)
	}
	includeDeleted, _ := strconv.ParseBool(c.QueryParam("deleted"))
	list, err := h.svc.List(c.Request().Context(), includeDeleted)
	if err != nil {
		return h.respondProfilesError(c, err)
	}
	return httpx.Data(c, list)
}

// HandleCreateProfile
//
//	@summary creates a profile.
//	@desc The avatar must be an id from /api/v1/avatars. The PIN is optional (4-6 digits).
//	@route /api/v1/profiles [POST]
//	@returns profiles.Profile
func (h *Handler) HandleCreateProfile(c echo.Context) error {
	if h.svc == nil {
		return h.profilesUnavailable(c)
	}
	var b profiles.CreateInput
	if err := c.Bind(&b); err != nil {
		return httpx.StatusError(c, http.StatusBadRequest, err)
	}
	p, err := h.svc.Create(c.Request().Context(), b)
	if err != nil {
		return h.respondProfilesError(c, err)
	}
	h.seedViewerSettings(c.Request().Context(), p)
	return httpx.Data(c, p)
}

// seedViewerSettings gives a new profile the server's values of the per-profile settings (#101).
// If they can't be saved the profile still exists and those fields follow the server's values.
func (h *Handler) seedViewerSettings(ctx context.Context, p *profiles.Profile) {
	if h.ports.ViewerDefaults == nil || h.settings == nil || p == nil {
		return
	}
	defaults := h.ports.ViewerDefaults()
	if defaults == nil {
		return
	}
	_, _ = h.settings.Update(ctx, p.ID, func(cur *settings.ProfileSettings) error {
		*cur = *cur.WithDefaults(defaults)
		return nil
	})
}

// ownProfile returns the request's profile when it is profile id (#101: a profile's name, avatar
// and PIN are changed from its own session), else writes 403 PROFILE_REQUIRED (no profile) or
// PROFILE_NOT_YOURS.
func (h *Handler) ownProfile(c echo.Context, id int64) (*profiles.Profile, error) {
	cur := profiles.FromContext(c.Request().Context())
	if cur == nil {
		return nil, h.respondProfilesError(c, profiles.ErrProfileRequired)
	}
	if cur.ID != id {
		return nil, h.respondProfilesError(c, profiles.ErrNotYours)
	}
	return cur, nil
}

// HandleUpdateProfile
//
//	@summary updates a profile (name, avatar, color, order, score format, title language).
//	@desc Only from a session of that profile (#101): another profile's answers 403 PROFILE_NOT_YOURS, none 403 PROFILE_REQUIRED.
//	@route /api/v1/profiles/{id} [PATCH]
//	@param id - int - true - "The profile ID"
//	@returns profiles.Profile
func (h *Handler) HandleUpdateProfile(c echo.Context) error {
	if h.svc == nil {
		return h.profilesUnavailable(c)
	}
	id, err := profileIDParam(c)
	if err != nil {
		return h.respondProfilesError(c, err)
	}
	if cur, err := h.ownProfile(c, id); cur == nil {
		return err
	}
	var b profiles.UpdateInput
	if err := c.Bind(&b); err != nil {
		return httpx.StatusError(c, http.StatusBadRequest, err)
	}
	p, err := h.svc.Update(c.Request().Context(), id, b)
	if err != nil {
		return h.respondProfilesError(c, err)
	}
	return httpx.Data(c, p)
}

// HandleDeleteProfile
//
//	@summary moves a profile to the trash.
//	@desc It can be restored for 30 days; then it is purged with all its data.
//	@route /api/v1/profiles/{id} [DELETE]
//	@param id - int - true - "The profile ID"
//	@returns bool
func (h *Handler) HandleDeleteProfile(c echo.Context) error {
	if h.svc == nil {
		return h.profilesUnavailable(c)
	}
	id, err := profileIDParam(c)
	if err != nil {
		return h.respondProfilesError(c, err)
	}
	if err := h.svc.Delete(c.Request().Context(), id); err != nil {
		return h.respondProfilesError(c, err)
	}
	if h.runtimeOn() {
		h.lists().ForgetProfile(id)
		h.tags.UntagProfile(id)
		h.settings.Forget(id)
		if h.viewers != nil {
			h.viewers.ForgetProfile(id) // phase 2
		}
	}
	if cur := profiles.FromContext(c.Request().Context()); cur != nil && cur.ID == id {
		h.clearProfileCookie(c)
	}
	return httpx.Data(c, true)
}

// HandleRestoreProfile
//
//	@summary restores a profile from the trash.
//	@route /api/v1/profiles/{id}/restore [POST]
//	@param id - int - true - "The profile ID"
//	@returns profiles.Profile
func (h *Handler) HandleRestoreProfile(c echo.Context) error {
	if h.svc == nil {
		return h.profilesUnavailable(c)
	}
	id, err := profileIDParam(c)
	if err != nil {
		return h.respondProfilesError(c, err)
	}
	p, err := h.svc.Restore(c.Request().Context(), id)
	if err != nil {
		return h.respondProfilesError(c, err)
	}
	return httpx.Data(c, p)
}

// HandleSetProfilePin
//
//	@summary sets, changes or removes (pin: null) a profile's PIN.
//	@desc Any change closes the profile's open sessions.
//	@desc Only from a session of that profile (#101). If it has a PIN, send it as currentPin, unless this device entered the profile with the PIN less than 10 minutes ago (the TV's edit screen); a missing or old one answers 403 PROFILE_PIN_REQUIRED, a wrong one 403 PROFILE_WRONG_PIN (it counts towards the lock).
//	@desc Removing another profile's PIN (pin: null) is still allowed, as before: it is how a forgotten PIN is reset until the admin panel takes it over. Setting or changing another profile's PIN answers 403 PROFILE_NOT_YOURS.
//	@route /api/v1/profiles/{id}/pin [PUT]
//	@param id - int - true - "The profile ID"
//	@returns bool
func (h *Handler) HandleSetProfilePin(c echo.Context) error {
	if h.svc == nil {
		return h.profilesUnavailable(c)
	}
	id, err := profileIDParam(c)
	if err != nil {
		return h.respondProfilesError(c, err)
	}
	type body struct {
		Pin        *string `json:"pin"`
		CurrentPin *string `json:"currentPin"`
	}
	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.StatusError(c, http.StatusBadRequest, err)
	}
	ctx := c.Request().Context()
	removing := b.Pin == nil || *b.Pin == ""
	if cur := profiles.FromContext(ctx); cur == nil || cur.ID != id {
		if !removing {
			_, err := h.ownProfile(c, id)
			return err
		}
		// A forgotten PIN: removing it stays possible without the profile's session until the
		// admin panel (#101, PR 2) takes it over. It shows in Recent changes.
		if err := h.svc.SetPin(ctx, id, nil); err != nil {
			return h.respondProfilesError(c, err)
		}
		return httpx.Data(c, true)
	}
	currentPin := ""
	if b.CurrentPin != nil {
		currentPin = *b.CurrentPin
	}
	if err := h.svc.ChangePin(ctx, id, profiles.ChangePinInput{NewPin: b.Pin, CurrentPin: currentPin, ClientID: h.clientID(c)}); err != nil {
		return h.respondProfilesError(c, err)
	}
	return httpx.Data(c, true)
}

// HandleSelectProfile
//
//	@summary enters a profile on this device and returns its session token.
//	@desc Send the token in X-Seanime-Profile (or rely on the HttpOnly Seanime-Profile cookie on the web).
//	@desc It lasts 24 h at most, is bound to this client id and must not be persisted by clients.
//	@route /api/v1/profiles/{id}/select [POST]
//	@param id - int - true - "The profile ID"
//	@returns profiles.ProfileSession
func (h *Handler) HandleSelectProfile(c echo.Context) error {
	if h.svc == nil {
		return h.profilesUnavailable(c)
	}
	id, err := profileIDParam(c)
	if err != nil {
		return h.respondProfilesError(c, err)
	}
	type body struct {
		Pin string `json:"pin"`
	}
	var b body
	if c.Request().ContentLength != 0 {
		if err := c.Bind(&b); err != nil {
			return httpx.StatusError(c, http.StatusBadRequest, err)
		}
	}
	platform := h.clientPlatform(c)
	sess, err := h.svc.Select(c.Request().Context(), id, b.Pin, h.clientID(c), platform)
	if err != nil {
		return h.respondProfilesError(c, err)
	}

	// Session cookie (no Expires): closing the browser forgets the profile, so the
	// selector is shown again on the next launch. The token itself expires in <= 24 h.
	c.SetCookie(&http.Cookie{
		Name:     profiles.CookieName,
		Value:    sess.ProfileToken,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.trustedHTTPS(c.Request()),
	})
	return httpx.Data(c, sess)
}

// HandleProfileLogout
//
//	@summary leaves the current profile on this device.
//	@route /api/v1/profiles/logout [POST]
//	@returns bool
func (h *Handler) HandleProfileLogout(c echo.Context) error {
	if h.svc == nil {
		return h.profilesUnavailable(c)
	}
	if clientID := h.clientID(c); clientID != "" {
		if err := h.svc.Logout(c.Request().Context(), clientID); err != nil {
			return h.respondProfilesError(c, err)
		}
		if h.runtimeOn() {
			h.tags.Untag(clientID)
		}
	}
	h.clearProfileCookie(c)
	return httpx.Data(c, true)
}

// HandleGetProfileAudit
//
//	@summary returns the latest profile management actions (who did what, when).
//	@route /api/v1/profiles/audit [GET]
//	@returns []profiles.ProfileAuditEntry
func (h *Handler) HandleGetProfileAudit(c echo.Context) error {
	if h.svc == nil {
		return h.profilesUnavailable(c)
	}
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	list, err := h.svc.AuditLog(c.Request().Context(), limit)
	if err != nil {
		return h.respondProfilesError(c, err)
	}
	return httpx.Data(c, list)
}

func (h *Handler) clearProfileCookie(c echo.Context) {
	c.SetCookie(&http.Cookie{
		Name:     profiles.CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.trustedHTTPS(c.Request()),
	})
}
