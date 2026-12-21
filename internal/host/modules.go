package host

import (
	"context"
	"os"
	"seanime/internal/modules/catalog"
	"seanime/internal/modules/episodetags"
	"seanime/internal/modules/library"
	"seanime/internal/modules/subtranslate"
	subtranslatecontracts "seanime/internal/modules/subtranslate/contracts"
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
	mods := []Module{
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
		// The current profile's lists (refactor step S-12 moved their routes here; the lists
		// themselves moved in S-17d).
		library.New(library.Deps{Lists: deps.ProfileLists, RefreshCollection: deps.RefreshCollection}),
	}
	// The automatic subtitle translation (Garceslab Anime, docs/features/subtitle-translation.md),
	// before profiles and playback so it stops after them; the external player link asks it for the file's
	// translation state (opened lazily: its database opens on the first call or at Routes).
	st := deps.Subtranslate
	st.Logger, st.Bus, st.DataDir = deps.Logger, deps.Bus, deps.DataDir
	subtranslateModule := subtranslate.New(st)
	mods = append(mods, subtranslateModule)
	deps.PlaybackPorts.SubtitleStatus = func(ctx context.Context, req subtranslatecontracts.FileRequest) subtranslatecontracts.JobStatus {
		svc := subtranslateModule.Service()
		if svc == nil {
			return subtranslatecontracts.JobStatus{State: subtranslatecontracts.StateDisabled}
		}
		return svc.StreamStatus(ctx, req)
	}
	// "Prepare the next episode" (#76) is a server setting (Settings → Translation), not a
	// profile's: playback asks the translation module.
	deps.PlaybackPorts.PrepareNextEnabled = func(context.Context, int64) bool { return subtranslateModule.PrepareNextEnabled() }
	// The profiles (refactor step S-12): core.NewApp built the module (openProfiles); it gets its
	// endpoints' ports now that core.App exists.
	if deps.Profiles != nil {
		deps.Profiles.SetPorts(deps.ProfilesPorts)
		mods = append(mods, deps.Profiles)
	}
	// The playback module (refactor step S-15): core.NewApp built it (newPlayback); its routes (the
	// per-device manual tracking) get their ports now that core.App exists.
	if deps.Playback != nil {
		deps.Playback.SetPorts(deps.PlaybackPorts)
		mods = append(mods, deps.Playback)
	}
	// The extensions module (refactor step S-18b): core.NewApp built it (newExtensions); its routes
	// (the extension routes) get their ports now that core.App exists.
	if deps.Extensions != nil {
		deps.Extensions.SetPorts(deps.ExtensionsPorts)
		mods = append(mods, deps.Extensions)
	}
	return mods
}
