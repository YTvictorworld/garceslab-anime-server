package webapi

import (
	"net/http"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/shared/httpx"

	"github.com/labstack/echo/v4"
)

// HandleLogin
//
//	@summary logs in the user by saving the JWT token in the database.
//	@desc This is called when the JWT token is obtained from AniList after logging in with redirection on the client.
//	@desc It also fetches the Viewer data from AniList and saves it in the database.
//	@desc It creates a new handlers.Status and refreshes App modules.
//	@route /api/v1/auth/login [POST]
//	@returns system.Status
func (h *Handler) HandleLogin(c echo.Context) error {

	type body struct {
		Token string `json:"token"`
	}

	var b body

	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	if h.App.HasProfilesRuntime() { // profiles-hook: profiles never log in to AniList
		return httpx.StatusError(c, http.StatusGone, profiles.ErrAnilistLoginDisabled)
	}

	if err := h.App.LoginToAnilist(b.Token); err != nil {
		return httpx.Error(c, err)
	}

	// Create a new status
	status := h.NewStatus(c)

	// Return new status
	return httpx.Data(c, status)

}

// HandleLogout
//
//	@summary logs out the user by removing JWT token from the database.
//	@desc It removes JWT token and Viewer data from the database.
//	@desc It creates a new handlers.Status and refreshes App modules.
//	@route /api/v1/auth/logout [POST]
//	@returns system.Status
func (h *Handler) HandleLogout(c echo.Context) error {
	h.App.LogoutFromAnilist()

	status := h.NewStatus(c)
	return httpx.Data(c, status)
}
