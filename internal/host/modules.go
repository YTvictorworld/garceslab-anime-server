package host

import (
	"os"
	"seanime/internal/modules/episodetags"
)

// activeModules builds the modules of the normal build, in start order. A module is added here
// when it moves to internal/modules; each gets only the dependencies it uses.
func activeModules(deps Deps) []Module {
	return []Module{
		// Canon/filler/recap episode tags (refactor step S-08, the first module).
		episodetags.New(episodetags.Deps{
			Logger:    deps.Logger,
			Config:    episodeTagsConfig(os.Getenv),
			DataDir:   deps.DataDir,
			IsOffline: deps.IsOffline,
			Catalog:   deps.Catalog,
		}),
	}
}
