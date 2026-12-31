package debridstream

import playback "seanime/internal/modules/playback/contracts"

// The stream types are the module's contract (refactor step S-15 (b) moved them to
// internal/modules/playback/contracts); these names keep the stream start's code unchanged.
type (
	DirectStreamEvent             = playback.DirectStreamEvent
	DirectStreamObserver          = playback.DirectStreamObserver
	DirectStreamInfo              = playback.DirectStreamInfo
	StreamPlaybackType            = playback.StreamPlaybackType
	StreamStatus                  = playback.StreamStatus
	StreamState                   = playback.StreamState
	StartStreamOptions            = playback.StartStreamOptions
	CancelStreamOptions           = playback.CancelStreamOptions
	FilePreview                   = playback.FilePreview
	GetTorrentFilePreviewsOptions = playback.GetTorrentFilePreviewsOptions
	TrackPreferenceFunc           = playback.TrackPreferenceFunc
	StreamResolutionFunc          = playback.StreamResolutionFunc
)

const (
	StreamStatusDownloading = playback.StreamStatusDownloading
	StreamStatusReady       = playback.StreamStatusReady
	StreamStatusFailed      = playback.StreamStatusFailed
	StreamStatusStarted     = playback.StreamStatusStarted
	StreamStatusStopped     = playback.StreamStatusStopped

	DirectStreamResolving = playback.DirectStreamResolving
	DirectStreamReady     = playback.DirectStreamReady
	DirectStreamFailed    = playback.DirectStreamFailed

	PlaybackTypeNone           = playback.PlaybackTypeNone
	PlaybackTypeNoneAndAwait   = playback.PlaybackTypeNoneAndAwait
	PlaybackTypeDefault        = playback.PlaybackTypeDefault
	PlaybackTypeNativePlayer   = playback.PlaybackTypeNativePlayer
	PlaybackTypeBrowser        = playback.PlaybackTypeBrowser
	PlaybackTypeExternalPlayer = playback.PlaybackTypeExternalPlayer
)

// ErrDownloadAlreadyActive is the contract's error.
var ErrDownloadAlreadyActive = playback.ErrDownloadAlreadyActive

var _ playback.DebridClient = (*Repository)(nil)
