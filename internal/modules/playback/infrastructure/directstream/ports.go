package directstream

import (
	"seanime/internal/modules/playback/application/debridstream"
	"seanime/internal/player"
)

// The options and settings are the player port's (internal/player, refactor step S-15 (c));
// these names keep the manager's code unchanged.
type (
	PlayLocalFileOptions     = player.PlayLocalFileOptions
	PlayUrlStreamOptions     = player.PlayUrlStreamOptions
	PlayTorrentStreamOptions = player.PlayTorrentStreamOptions
	Settings                 = player.DirectStreamSettings
	// PlayDebridStreamOptions are the debrid stream start's (its DirectStreams port).
	PlayDebridStreamOptions = debridstream.PlayDebridStreamOptions
	// WatchHLSOptions is a browser's playback session (the start's DirectStreams port, #100).
	WatchHLSOptions = debridstream.WatchHLSOptions
)

var (
	_ player.DirectStreams       = (*Manager)(nil)
	_ debridstream.DirectStreams = (*Manager)(nil)
)
