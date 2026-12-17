package continuity

import (
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	librarycontinuity "seanime/internal/modules/library/contracts/continuity"
	"seanime/internal/releases/localfile"
)

// WatchHistoryItemRequestedEvent is triggered when a watch history item is requested.
// Prevent default to skip getting the watch history item from the file cache, in this case the event should have a valid WatchHistoryItem object or set it to nil to indicate that the watch history item was not found.
type WatchHistoryItemRequestedEvent struct {
	hook_resolver.Event
	MediaId int `json:"mediaId"`
	// Empty WatchHistoryItem object, will be used if the hook prevents the default behavior
	WatchHistoryItem *librarycontinuity.WatchHistoryItem `json:"watchHistoryItem"`
}

// WatchHistoryItemUpdatedEvent is triggered when a watch history item is updated.
type WatchHistoryItemUpdatedEvent struct {
	hook_resolver.Event
	WatchHistoryItem *librarycontinuity.WatchHistoryItem `json:"watchHistoryItem"`
}

type WatchHistoryLocalFileEpisodeItemRequestedEvent struct {
	hook_resolver.Event
	Path string
	// All scanned local files
	LocalFiles []*localfile.LocalFile
	// Empty WatchHistoryItem object, will be used if the hook prevents the default behavior
	WatchHistoryItem *librarycontinuity.WatchHistoryItem `json:"watchHistoryItem"`
}

type WatchHistoryStreamEpisodeItemRequestedEvent struct {
	hook_resolver.Event
	Episode int
	MediaId int
	// Empty WatchHistoryItem object, will be used if the hook prevents the default behavior
	WatchHistoryItem *librarycontinuity.WatchHistoryItem `json:"watchHistoryItem"`
}
