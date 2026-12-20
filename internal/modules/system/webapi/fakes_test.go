package webapi

import (
	"net/http"
	"seanime/internal/database/models"
	"strings"

	"github.com/labstack/echo/v4"
)

// noSecurity is a Security that refuses nothing: the request's client id is the client identity
// middleware's ("Seanime-Client-Id" in the context).
type noSecurity struct{}

func (noSecurity) GuardStrictLocalOnlyAction(echo.Context) error        { return nil }
func (noSecurity) GuardStrictFilesystemPath(echo.Context, string) error { return nil }
func (noSecurity) GuardPrivilegedLocalExecution(echo.Context) error     { return nil }
func (noSecurity) IsStrictModeSensitive(*http.Request) bool             { return false }
func (noSecurity) GuardWebsocket(echo.Context) (bool, error)            { return false, nil }
func (noSecurity) WebsocketOriginPermitted(*http.Request) bool          { return true }
func (noSecurity) ContextClientPlatform(echo.Context) string            { return "" }
func (noSecurity) ClientIdentityProof(clientID string) string           { return "proof-" + clientID }
func (noSecurity) ContextClientID(c echo.Context) string {
	id, _ := c.Get("Seanime-Client-Id").(string)
	return strings.TrimSpace(id)
}

// noProfileHooks are ProfileHooks without profiles.
type noProfileHooks struct{}

func (noProfileHooks) TagWebsocketProfile(echo.Context, string)                   {}
func (noProfileHooks) ProfileTheme(echo.Context) (*models.Theme, bool)            { return nil, false }
func (noProfileHooks) SaveProfileTheme(echo.Context, *models.Theme) (bool, error) { return false, nil }
