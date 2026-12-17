package host

import (
	"os"
	"seanime/internal/modules/catalog"
	"seanime/internal/modules/episodetags"
	"seanime/internal/modules/titleindex"
	"seanime/internal/modules/tvupdates"
)

// activeModules builds the modules of the normal build, in start order. A module is added here
// when it moves to internal/modules; each gets only the dependencies it uses.
func activeModules(deps Deps) []Module {
	// What the server knows about anime and manga as titles (refactor step S-17b). It comes
	// first: the modules after it get its contract in deps.Catalog.
	catalogModule := catalog.New(catalog.Deps{ActivePlatform: deps.ActivePlatform, Cache: deps.CatalogCache})
	deps.Catalog = catalogModule.Catalog()
	return []Module{
		catalogModule,
		// Canon/filler/recap episode tags (refactor step S-08, the first module).
		episodetags.New(episodetags.Deps{
			Logger:    deps.Logger,
			Config:    episodeTagsConfig(os.Getenv),
			DataDir:   deps.DataDir,
			IsOffline: deps.IsOffline,
			Catalog:   deps.Catalog,
		}),
		// Search as you type from a local index of anime titles (refactor step S-09).
		titleindex.New(titleindex.Deps{
			Logger:    deps.Logger,
			DataDir:   deps.DataDir,
			IsOffline: deps.IsOffline,
			Config:    titleIndexConfig(os.Getenv),
		}),
		// The proxy to the optional TV app updater (refactor step S-09).
		tvupdates.New(tvupdates.Deps{
			Logger:   deps.Logger,
			DataDir:  deps.DataDir,
			Config:   tvUpdatesConfig(os.Getenv),
			Playback: deps.TVPlayback,
		}),
	}
}
