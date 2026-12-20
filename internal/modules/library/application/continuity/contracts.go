package continuity

import continuity "seanime/internal/modules/library/contracts/continuity"

// The contract's types and constants under their old names, so the manager's files read as
// before the move (refactor step S-17c). Legacy code imports the contract, not these.
type (
	Kind                          = continuity.Kind
	Settings                      = continuity.Settings
	ExternalPlayerEpisodeDetails  = continuity.ExternalPlayerEpisodeDetails
	WatchHistory                  = continuity.WatchHistory
	WatchHistoryItem              = continuity.WatchHistoryItem
	WatchHistoryItemResponse      = continuity.WatchHistoryItemResponse
	UpdateWatchHistoryItemOptions = continuity.UpdateWatchHistoryItemOptions
	HistoryStore                  = continuity.HistoryStore
	EpisodeProgress               = continuity.EpisodeProgress
	EpisodeProgressByMedia        = continuity.EpisodeProgressByMedia
	EpisodeProgressStore          = continuity.EpisodeProgressStore
)

const (
	OnlinestreamKind     = continuity.OnlinestreamKind
	MediastreamKind      = continuity.MediastreamKind
	ExternalPlayerKind   = continuity.ExternalPlayerKind
	MaxWatchHistoryItems = continuity.MaxWatchHistoryItems
	IgnoreRatioThreshold = continuity.IgnoreRatioThreshold
)

var _ continuity.Manager = (*Manager)(nil)
