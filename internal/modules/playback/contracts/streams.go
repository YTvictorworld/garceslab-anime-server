package playback

import (
	"context"
	"errors"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/playback/domain"
)

// Streams starts and cancels the debrid streams: one slot for the relayed stream (played through
// the server) and one per client for direct streams (the client plays the debrid link itself). It
// is the debrid stream start of application/debridstream.
type Streams interface {
	// StartStream chooses the release and file, adds it to the debrid service, waits for the link
	// and hands it over (events, the direct stream manager or the client).
	StartStream(ctx context.Context, opts *StartStreamOptions) error
	// CancelStream cancels the relayed stream.
	CancelStream(opts *CancelStreamOptions)
	// CancelStreamFor cancels the client's direct stream, else the relayed one.
	CancelStreamFor(clientId string, opts *CancelStreamOptions)
	// CancelDirectStream cancels only the client's direct stream; false if it had none.
	CancelDirectStream(clientId string, opts *CancelStreamOptions) bool
	// CancelDirectStreamOf cancels the client's direct stream only if it was started for viewer
	// session sessionId (WithViewerSession) or without one (a plugin's start); false otherwise.
	// A newer start's stream, which has its own session, stays.
	CancelDirectStreamOf(clientId, sessionId string, opts *CancelStreamOptions) bool
	// GetStreamURL returns the URL of the relayed stream.
	GetStreamURL() (string, bool)
	// GetStreamURLFor returns the URL of the client's direct stream, else the relayed one.
	GetStreamURLFor(clientId string) (string, bool)
	// GetPreviousStreamOptions returns the options of the last relayed start.
	GetPreviousStreamOptions() (*StartStreamOptions, bool)
	// DirectStreamClientIds lists the clients that have a direct stream slot.
	DirectStreamClientIds() []string
	// SetDirectStreamObserver sets who hears how each direct stream went (the viewer sessions).
	SetDirectStreamObserver(f DirectStreamObserver)
	// SetTrackPreference sets where a start reads the requesting profile's TV player languages
	// for the subtitle-aware auto-select (profiles-hook).
	SetTrackPreference(f TrackPreferenceFunc)
	// SetStreamResolution sets where a start (and a release chosen ahead) reads the preferred
	// stream resolution of the profile in its context (#101; profiles-hook).
	SetStreamResolution(f StreamResolutionFunc)
}

// DebridTorrents is the rest of the debrid client: the active provider, the torrents on the
// account, their file previews and the local downloads.
type DebridTorrents interface {
	GetProvider() (debrid.Provider, error)
	HasProvider() bool
	AddAndQueueTorrent(opts debrid.AddTorrentOptions, destination string, mId int) (string, error)
	GetTorrentInfo(opts debrid.GetTorrentInfoOptions) (*debrid.TorrentInfo, error)
	GetTorrentFilePreviewsFromManualSelection(opts *GetTorrentFilePreviewsOptions) ([]*FilePreview, error)
	DownloadTorrent(item debrid.TorrentItem, destination string) error
	CancelDownload(itemID string) error
	IsDownloadActive(itemID string) bool
}

// DebridClient is the debrid client: its streams and its torrents.
type DebridClient interface {
	Streams
	DebridTorrents
}

// TrackPreferenceFunc returns the TV player's language preferences of the profile in ctx
// (comma-separated subtitle and audio languages, ignored subtitle labels); ok is false when the
// profile has none.
type TrackPreferenceFunc func(ctx context.Context) (subtitles, audio, ignored string, ok bool)

// StreamResolutionFunc returns the preferred stream resolution of the profile in ctx ("" = the
// highest); ok is false when there is no profile or it has none (the server's value applies).
type StreamResolutionFunc func(ctx context.Context) (resolution string, ok bool)

// ErrDownloadAlreadyActive is DownloadTorrent's error for an item already downloading.
var ErrDownloadAlreadyActive = errors.New("debrid: download already active")

type (
	// DirectStreamEvent is what the observer of direct streams hears.
	DirectStreamEvent string

	// DirectStreamObserver hears how the direct stream of a client went
	// (Garceslab Anime: the viewer sessions registry frees a slot on failure).
	DirectStreamObserver func(clientId string, info DirectStreamInfo, ev DirectStreamEvent)

	// DirectStreamInfo describes a direct stream for its observer (never the link).
	DirectStreamInfo struct {
		MediaId       int
		EpisodeNumber int
		MediaTitle    string
		// SessionId is the viewer session the stream was started for ("": none, see
		// WithViewerSession).
		SessionId string
	}

	StreamPlaybackType string

	StreamStatus string

	StreamState struct {
		Status      StreamStatus `json:"status"`
		TorrentName string       `json:"torrentName"`
		Message     string       `json:"message"`
		// Garceslab Anime: a "failed" state's machine code and whether trying again can work,
		// as in the structured HTTP errors (#14), when the failure has one (SEARCH_RATE_LIMITED:
		// the release search is rate limited). Left out otherwise.
		ErrorCode string `json:"errorCode,omitempty"`
		Retryable *bool  `json:"retryable,omitempty"`
	}

	StartStreamOptions struct {
		MediaId           int
		EpisodeNumber     int                         // RELATIVE Episode number to identify the file
		AniDBEpisode      string                      // Anizip episode
		Torrent           *hibiketorrent.AnimeTorrent // Selected torrent
		FileId            string                      // File ID or index
		FileIndex         *int                        // Index of the file to stream (Manual selection)
		UserAgent         string
		ClientId          string
		PlaybackType      StreamPlaybackType
		AutoSelect        bool
		BatchEpisodeFiles *hibiketorrent.BatchEpisodeFiles
		// Garceslab Anime (#100): a "browser" start's device capabilities, the quality it asked
		// for ("": the network's default) and the network it connects from ("lan", "tailnet",
		// "internet"). Old clients send none of them.
		ClientProfile *domain.ClientProfile
		Quality       string
		Network       string
		// AudioTrack is the audio track a "browser" start asks for (0: the file's default). The
		// browser's player starts the same episode again with it when the person picks another
		// track during direct play in a browser that plays only one (#100, plan §9.3).
		AudioTrack int64
		// QualityByNetwork is the person's quality pick remembered per place, keyed "home" and
		// "away" (domain.NetworkClass): the server uses the one for where the device is now.
		QualityByNetwork map[string]string
		// OriginalStalled says the original stalled in the browser (direct play or Auto's
		// copied original, #100): Auto converts, starting under the original's bitrate.
		OriginalStalled bool
		// ReuseRelease starts the release and file this client's last start of the same episode
		// played (a browser start, the link of a direct play such as the TV's, or the relayed
		// stream), without auto-select (the "start again": another audio track, a codec it failed
		// on, the TV handing the release to the server). Without such a record the start runs as
		// asked.
		ReuseRelease bool
	}

	CancelStreamOptions struct {
		// Whether to remove the torrent from the debrid service
		RemoveTorrent bool `json:"removeTorrent"`
		// NotifyStartStopped (server only): the player of a stream still starting is closed,
		// quietly (no error: the client stopped it itself). The viewer sessions set it when a
		// session ends for the client's own "stopped", which sends the client no other event.
		NotifyStartStopped bool `json:"-"`
	}
)

const (
	StreamStatusDownloading StreamStatus = "downloading"
	StreamStatusReady       StreamStatus = "ready"
	StreamStatusFailed      StreamStatus = "failed"
	StreamStatusStarted     StreamStatus = "started"
	// StreamStatusStopped (Garceslab Anime, #376 review): the start was stopped because its device
	// ended its own viewing session (it left the player) before the link came. Not an error: a
	// client drops its loading state without a message.
	StreamStatusStopped StreamStatus = "stopped"
)

const (
	DirectStreamResolving DirectStreamEvent = "resolving" // the media is known (MediaTitle set)
	DirectStreamReady     DirectStreamEvent = "ready"
	DirectStreamFailed    DirectStreamEvent = "failed"
)

// IsDirect reports whether the client plays the debrid link itself (Garceslab
// Anime): the server only resolves the link and never relays the video.
func (t StreamPlaybackType) IsDirect() bool {
	switch t {
	case PlaybackTypeExternalPlayer, PlaybackTypeNone, PlaybackTypeNoneAndAwait:
		return true
	}
	return false
}

const (
	PlaybackTypeNone           StreamPlaybackType = "none"
	PlaybackTypeNoneAndAwait   StreamPlaybackType = "noneAndAwait"
	PlaybackTypeDefault        StreamPlaybackType = "default"
	PlaybackTypeNativePlayer   StreamPlaybackType = "nativeplayer"
	PlaybackTypeExternalPlayer StreamPlaybackType = "externalPlayerLink"
	// PlaybackTypeBrowser is a browser that says what it plays (#100): once the link is ready the
	// server chooses the path, plays the file directly when the browser can, and otherwise opens
	// a playback session that repackages it.
	PlaybackTypeBrowser StreamPlaybackType = "browser"
)

// TakesViewerSession reports whether a start takes one of the viewer sessions (up to three at
// once) rather than the single relayed playback lane: the direct streams, and a browser's start,
// whose repackaging session is its own (#100).
func (t StreamPlaybackType) TakesViewerSession() bool {
	return t.IsDirect() || t == PlaybackTypeBrowser
}

type (
	FilePreview struct {
		Path                  string `json:"path"`
		DisplayPath           string `json:"displayPath"`
		DisplayTitle          string `json:"displayTitle"`
		EpisodeNumber         int    `json:"episodeNumber"`
		RelativeEpisodeNumber int    `json:"relativeEpisodeNumber"`
		IsLikely              bool   `json:"isLikely"`
		Index                 int    `json:"index"`
		FileId                string `json:"fileId"`
	}

	GetTorrentFilePreviewsOptions struct {
		Torrent        *hibiketorrent.AnimeTorrent
		Magnet         string
		EpisodeNumber  int
		AbsoluteOffset int
		Media          *anilist.BaseAnime
	}
)
