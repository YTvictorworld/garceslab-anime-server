package contracts

import (
	"seanime/internal/modules/extensions/contracts/hook_resolver"
)

// The filler manager fired this hook for online streaming episodes (internal/library/fillermanager
// before online streaming was parked). The hook still exists for plugins and never fires.

// HydrateOnlinestreamFillerDataRequestedEvent is triggered when the filler manager requests to hydrate the filler data for online streaming episodes.
// This is used by the online streaming episode list.
// Prevent default to skip the default behavior and return your own data.
type HydrateOnlinestreamFillerDataRequestedEvent struct {
	hook_resolver.Event
	Episodes []*Episode `json:"episodes"`
}
