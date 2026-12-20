package webapi

import (
	"seanime/internal/core"
	"seanime/internal/host/legacyapp"
	"seanime/internal/modules/security"
)

// newTestWebHandler builds the playback routes that moved from internal/handlers on app, with the
// security module's checks, as internal/host builds them.
func newTestWebHandler(app *core.App) *WebHandler {
	legacy := legacyapp.New(app)
	return NewWebHandler(WebDeps{App: legacy, Security: security.New(security.Deps{App: legacy}).Guards()})
}
