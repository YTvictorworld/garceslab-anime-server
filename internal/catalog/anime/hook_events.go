package anime

import (
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
)

/////////////////////////////////////

// AnimeScheduleItemsEvent is triggered when the schedule items are being returned.
type AnimeScheduleItemsEvent struct {
	hook_resolver.Event
	AnimeCollection *anilist.AnimeCollection `json:"animeCollection"`
	Items           []*ScheduleItem          `json:"items"`
}
