package torrent

import (
	"seanime/internal/catalog/metadata_provider"
	extension "seanime/internal/modules/extensions/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/extensions/contracts/hook"
	"seanime/internal/util"
	"seanime/internal/util/result"
	"slices"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"golang.org/x/sync/singleflight"
)

type (
	Repository struct {
		logger                    *zerolog.Logger
		extensionBankRef          *util.Ref[extension.UnifiedBank]
		animeProviderSearchCaches *result.Map[string, *result.Cache[string, *SearchData]]
		settings                  RepositorySettings
		metadataProviderRef       *util.Ref[metadata_provider.Provider]
		mu                        sync.Mutex
		// hooks is the server's hook manager (S-18b (d); nil: no plugin hears them, tests only).
		hooks hook.Manager

		// Garceslab Anime: one upstream search for identical concurrent searches, from any
		// client, device or profile (search_upstream.go).
		searchFlight singleflight.Group
		// upstreamResults holds the providers' raw answers by flight key (search_upstream.go).
		upstreamResults *result.Cache[string, []*hibiketorrent.AnimeTorrent]
		// rateLimitMu guards rateLimitedUntil: per provider ID, when the server may ask it again
		// after it answered "too many requests" (search_upstream.go).
		rateLimitMu      sync.Mutex
		rateLimitedUntil map[string]time.Time
		// now is the clock of the rate-limit cooldown (tests replace it).
		now func() time.Time
		// upstreamTimeout is how long a search waits for its providers (tests shorten it).
		upstreamTimeout time.Duration
	}

	RepositorySettings struct {
		DefaultAnimeProvider string // Default torrent provider
		AutoSelectProvider   string
	}
)

type NewRepositoryOptions struct {
	Logger              *zerolog.Logger
	MetadataProviderRef *util.Ref[metadata_provider.Provider]
	ExtensionBankRef    *util.Ref[extension.UnifiedBank]
	// HookManager is the server's hook manager (S-18b (d)).
	HookManager hook.Manager
}

func NewRepository(opts *NewRepositoryOptions) *Repository {
	ret := &Repository{
		logger:                    opts.Logger,
		metadataProviderRef:       opts.MetadataProviderRef,
		extensionBankRef:          opts.ExtensionBankRef,
		animeProviderSearchCaches: result.NewMap[string, *result.Cache[string, *SearchData]](),
		settings:                  RepositorySettings{},
		mu:                        sync.Mutex{},
		hooks:                     opts.HookManager,
		rateLimitedUntil:          make(map[string]time.Time),
		upstreamResults:           result.NewCache[string, []*hibiketorrent.AnimeTorrent](),
		now:                       time.Now,
		upstreamTimeout:           defaultUpstreamTimeout,
	}

	// Garceslab Anime (refactor S-18b (c)): the bank's notices come through the server's event
	// bus, which closes the channels on shutdown; the loop then ends (it would otherwise spin on
	// the closed channels).
	sub := ret.extensionBankRef.Get().Subscribe("torrent-repository", extension.NoticeExtensionAdded, extension.NoticeExtensionRemoved)

	go func() {
		for {
			select {
			case _, ok := <-sub.OnExtensionAdded():
				if !ok {
					return
				}
				//r.logger.Debug().Msg("torrent repo: Anime provider extension added")
				ret.OnExtensionReloaded()
			case _, ok := <-sub.OnExtensionRemoved():
				if !ok {
					return
				}
				ret.OnExtensionReloaded()
			}
		}
	}()

	return ret
}
func (r *Repository) OnExtensionReloaded() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reloadExtensions()
}

// This is called each time a new extension is added or removed
func (r *Repository) reloadExtensions() {
	// Clear the search caches
	// Garceslab Anime: clear the map in place instead of replacing it. Searches read the field
	// without the repository lock, and the goroutine that pre-filled one cache per provider read
	// it after a newer reload had replaced it (a data race). Searches create a provider's cache
	// on first use (getAnimeSearchCache), so pre-filling isn't needed.
	r.animeProviderSearchCaches.Clear()
	r.upstreamResults.Clear()

	// Check if the default provider is in the list of providers
	//if r.settings.DefaultAnimeProvider != "" && r.settings.DefaultAnimeProvider != "none" {
	//	if _, ok := r.extensionBankRef.Get().Get(r.settings.DefaultAnimeProvider); !ok {
	//		//r.logger.Error().Str("defaultProvider", r.settings.DefaultAnimeProvider).Msg("torrent repo: Default torrent provider not found in extensions")
	//		// Set the default provider to empty
	//		r.settings.DefaultAnimeProvider = ""
	//	}
	//}

	//r.logger.Trace().Str("defaultProvider", r.settings.DefaultAnimeProvider).Msg("torrent repo: Reloaded extensions")
}

// SetSettings should be called after the repository is created and settings are refreshed
func (r *Repository) SetSettings(s *RepositorySettings) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.logger.Trace().Msg("torrent repo: Setting settings")

	if s != nil {
		r.settings = *s
	} else {
		r.settings = RepositorySettings{
			DefaultAnimeProvider: "",
		}
	}

	if r.settings.DefaultAnimeProvider == "none" {
		r.settings.DefaultAnimeProvider = ""
	}

	// Reload extensions after settings change
	r.reloadExtensions()
}

func (r *Repository) GetDefaultAnimeProviderExtension() (extension.AnimeTorrentProviderExtension, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	id := r.settings.DefaultAnimeProvider
	// if no selected default provider, get the first one
	if id == "" {
		ids := r.GetAllAnimeProviderExtensionIds()
		if len(ids) > 0 {
			id = ids[0]
		}
		if id == "" {
			return nil, false
		}
	}
	return r.GetAnimeProviderExtensionOrFirst(id)
}

func (r *Repository) GetSelectedAnimeProviderExtension() (extension.AnimeTorrentProviderExtension, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.settings.DefaultAnimeProvider == "" {
		return nil, false
	}
	return r.GetAnimeProviderExtension(r.settings.DefaultAnimeProvider)
}

// DEPRECATED: Use GetDefaultAnimeProviderExtension instead
func (r *Repository) GetAutoSelectProviderExtension() (extension.AnimeTorrentProviderExtension, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	provider := r.settings.AutoSelectProvider
	if provider == "" {
		id := r.settings.DefaultAnimeProvider
		if id == "" {
			ids := r.GetAllAnimeProviderExtensionIds()
			if len(ids) > 0 {
				id = ids[0]
			}
			if id == "" {
				return nil, false
			}
		}
		provider = id
	}
	return r.GetAnimeProviderExtensionOrFirst(provider)
}

func (r *Repository) GetAnimeProviderExtension(id string) (extension.AnimeTorrentProviderExtension, bool) {
	return extension.GetExtension[extension.AnimeTorrentProviderExtension](r.extensionBankRef.Get(), id)
}

// GetAnimeProviderExtensionOrFirst returns the extension with the given ID, or the first one if the extension is not found
func (r *Repository) GetAnimeProviderExtensionOrFirst(id string) (extension.AnimeTorrentProviderExtension, bool) {
	ext, found := extension.GetExtension[extension.AnimeTorrentProviderExtension](r.extensionBankRef.Get(), id)
	if !found {
		ids := r.GetAllAnimeProviderExtensionIds()
		// check if we find the default extension
		if r.settings.DefaultAnimeProvider != "" && slices.Contains(ids, r.settings.DefaultAnimeProvider) {
			id = r.settings.DefaultAnimeProvider
		} else if len(ids) > 0 {
			id = ids[0]
		} else {
			return nil, false
		}
		ext, _ = extension.GetExtension[extension.AnimeTorrentProviderExtension](r.extensionBankRef.Get(), id)
	}
	return ext, true
}

// GetAnimeProviderExtensionOrDefault returns the extension with the given ID, or the default one
func (r *Repository) GetAnimeProviderExtensionOrDefault(id string) (extension.AnimeTorrentProviderExtension, bool) {
	ext, found := extension.GetExtension[extension.AnimeTorrentProviderExtension](r.extensionBankRef.Get(), id)
	if !found {
		return r.GetDefaultAnimeProviderExtension()
	}
	return ext, true
}

func (r *Repository) GetAllAnimeProviderExtensionIds() []string {
	ids := make([]string, 0)
	extension.RangeExtensions[extension.AnimeTorrentProviderExtension](r.extensionBankRef.Get(), func(id string, ext extension.AnimeTorrentProviderExtension) bool {
		ids = append(ids, id)
		return true
	})
	return ids
}

func (r *Repository) GetAnimeProviderExtensionsBy(pred func(ext extension.AnimeTorrentProviderExtension) bool) []extension.AnimeTorrentProviderExtension {
	exts := make([]extension.AnimeTorrentProviderExtension, 0)
	extension.RangeExtensions[extension.AnimeTorrentProviderExtension](r.extensionBankRef.Get(), func(id string, ext extension.AnimeTorrentProviderExtension) bool {
		if pred(ext) {
			exts = append(exts, ext)
		}
		return true
	})
	return exts
}

// hookManager is the hook manager the torrent search's hooks run on: the server's (refactor step S-18b (d)),
// or none when it was built without one (tests).
func (r *Repository) hookManager() hook.Manager {
	return hook.OrNone(r.hooks)
}
