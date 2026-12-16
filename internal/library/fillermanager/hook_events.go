package fillermanager

import (
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
)

// HydrateFillerDataRequestedEvent is triggered when the filler manager requests to hydrate the filler data for an entry.
// This is used by the local file episode list.
// Prevent default to skip the default behavior and return your own data.
type HydrateFillerDataRequestedEvent struct {
	hook_resolver.Event
	Entry *anime.Entry `json:"entry"`
}

// HydrateEpisodeFillerDataRequestedEvent is triggered when the filler manager requests to hydrate the filler data for specific episodes.
// This is used by the torrent and debrid streaming episode list.
// Prevent default to skip the default behavior and return your own data.
type HydrateEpisodeFillerDataRequestedEvent struct {
	hook_resolver.Event
	Episodes []*anime.Episode `json:"episodes"`
}
