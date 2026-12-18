package debrid_client

import (
	"context"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"sync"
)

type (
	// StreamManager runs the debrid streams. Garceslab Anime (phase 2): a stream
	// is a streamSlot. Relayed streams (played through the server: "default"
	// media player, "nativeplayer" direct stream) keep upstream's single slot,
	// and starting one replaces the previous relayed stream. Direct streams
	// ("externalPlayerLink", "none", "noneAndAwait": the client gets the debrid
	// link and plays it itself) get one slot per client id, so several clients
	// resolve and watch at once; their status events only go to their client.
	// A relayed start never cancels another client's direct stream and vice versa.
	StreamManager struct {
		repository *Repository

		mu      sync.Mutex
		relayed *streamSlot
		direct  map[string]*streamSlot

		// findBest runs auto-select (Garceslab Anime: a seam for tests; nil =
		// repository.findBestTorrent).
		findBest func(ctx context.Context, provider debrid.Provider, media *anilist.CompleteAnime, episodeNumber int, onProgress func(string)) (*playbackTorrent, error)
	}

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
	}

	StreamPlaybackType string

	StreamStatus string

	StreamState struct {
		Status      StreamStatus `json:"status"`
		TorrentName string       `json:"torrentName"`
		Message     string       `json:"message"`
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
	}

	// ExternalPlayerLinkPayload is the external-player-open-url event of a
	// debrid stream played by the client. Garceslab Anime: it also names the
	// release and file the stream resolved (auto-select included), so a TV whose
	// link failed can ask again for a fresh link to the same file without
	// running auto-select again. Only the client that started it receives it.
	ExternalPlayerLinkPayload struct {
		Url           string                      `json:"url"`
		MediaId       int                         `json:"mediaId"`
		EpisodeNumber int                         `json:"episodeNumber"`
		MediaTitle    string                      `json:"mediaTitle"`
		Torrent       *hibiketorrent.AnimeTorrent `json:"torrent,omitempty"`
		FileId        string                      `json:"fileId,omitempty"`
	}

	CancelStreamOptions struct {
		// Whether to remove the torrent from the debrid service
		RemoveTorrent bool `json:"removeTorrent"`
	}
)

const (
	StreamStatusDownloading StreamStatus = "downloading"
	StreamStatusReady       StreamStatus = "ready"
	StreamStatusFailed      StreamStatus = "failed"
	StreamStatusStarted     StreamStatus = "started"
)

func NewStreamManager(repository *Repository) *StreamManager {
	return &StreamManager{
		repository: repository,
		direct:     map[string]*streamSlot{},
	}
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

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
)

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
