package autoselect

import releases "seanime/internal/modules/releases/contracts"

// The types other code shares with the auto-select are the releases module's contract
// (refactor step S-14). These names keep them as they were here, so the rules didn't change.
type (
	SelectionMode                 = releases.SelectionMode
	Result                        = releases.Result
	StreamAutoSelectStatusPayload = releases.StreamAutoSelectStatusPayload
	AutoSelectCandidate           = releases.AutoSelectCandidate
	TorrentWithCacheStatus        = releases.TorrentWithCacheStatus
	TorrentClient                 = releases.TorrentClient
)

const (
	SelectionModeTorrent = releases.SelectionModeTorrent
	SelectionModeDebrid  = releases.SelectionModeDebrid
)

var (
	ErrNoFileFound     = releases.ErrNoFileFound
	ErrNoTorrentsFound = releases.ErrNoTorrentsFound
)

// AutoSelect implements the contract.
var _ releases.AutoSelect = (*AutoSelect)(nil)
