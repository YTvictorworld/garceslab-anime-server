package debridstream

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
		// started is the release each client's last browser start played (started_release.go).
		started map[string]startedRelease

		// findBest runs auto-select (Garceslab Anime: a seam for tests; nil =
		// repository.findBestTorrent).
		findBest func(ctx context.Context, provider debrid.Provider, media *anilist.CompleteAnime, episodeNumber int, onProgress func(string)) (*playbackTorrent, error)

		// onStartRun hears each start's state machine when the start begins (a seam for tests;
		// nil: nobody).
		onStartRun func(*startRun)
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
		// SubtitleTranslation is the file's automatic subtitle translation state
		// (subtranslate.JobStatus; Garceslab Anime), left out when the server has none or it
		// didn't answer in time.
		SubtitleTranslation any `json:"subtitleTranslation,omitempty"`
	}
)

func NewStreamManager(repository *Repository) *StreamManager {
	return &StreamManager{
		repository: repository,
		direct:     map[string]*streamSlot{},
	}
}
