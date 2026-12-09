package host

import (
	"seanime/internal/core"
	"seanime/internal/shared/eventbus"
)

// legacyDeps builds the modules' dependencies from core.App, the bridge while the legacy code
// owns the logger, the configuration and the databases. It shrinks as core.App empties out and
// goes away with it (refactor step S-19).
func legacyDeps(app *core.App, bus *eventbus.Bus) Deps {
	return Deps{
		Logger: *app.Logger,
		Bus:    bus,
	}
}
