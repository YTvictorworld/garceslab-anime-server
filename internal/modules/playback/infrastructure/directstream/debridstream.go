package directstream

import (
	"context"
	"fmt"
	"net/http"
	anime "seanime/internal/library/entries"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	mkvparser "seanime/internal/modules/playback/infrastructure/matroska"
	"seanime/internal/player"
	"seanime/internal/util/result"
	"sync"
)

////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Debrid
////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

var _ Stream = (*DebridStream)(nil)

// DebridStream is a stream sourced from a debrid provider.
type DebridStream struct {
	httpBaseStream
	torrent       *hibiketorrent.AnimeTorrent
	streamReadyCh chan struct{} // Closed by the initiator when the stream URL is resolved

	// onFailed is the start's late-failure notifier (PlayDebridStreamOptions.OnFailed, #257),
	// called at most once.
	onFailed     func()
	onFailedOnce sync.Once
}

// notifyStartFailed tells the start that this stream failed before it could play (#257).
func (s *DebridStream) notifyStartFailed() {
	if s.onFailed == nil {
		return
	}
	s.onFailedOnce.Do(s.onFailed)
}

func (s *DebridStream) Type() player.PlaybackType {
	return player.PlaybackTypeDebrid
}

func (s *DebridStream) LoadPlaybackInfo() (*player.PlaybackInfo, error) {
	return s.httpBaseStream.loadPlaybackInfo(s.Type())
}

func (s *DebridStream) GetStreamHandler() http.Handler {
	return s.httpBaseStream.getStreamHandler(s)
}

func (s *DebridStream) GetAttachmentByName(filename string) (*mkvparser.AttachmentInfo, bool) {
	return getAttachmentByName(s.manager.playbackCtx, s, filename)
}

// PlayDebridStream is used by a module to load a new debrid stream.
func (m *Manager) PlayDebridStream(ctx context.Context, filepath string, opts PlayDebridStreamOptions) error {
	episodeCollection, err := anime.NewEpisodeCollection(anime.NewEpisodeCollectionOptions{
		HookManager:         m.hookManager,
		AnimeMetadata:       nil,
		Media:               opts.Media,
		MetadataProviderRef: m.metadataProviderRef,
		Logger:              m.Logger,
	})
	if err != nil {
		return fmt.Errorf("cannot play local file, could not create episode collection: %w", err)
	}

	episode, ok := episodeCollection.FindEpisodeByAniDB(opts.AnidbEpisode)
	if !ok {
		return fmt.Errorf("cannot play debrid stream, could not find episode: %s", opts.AnidbEpisode)
	}

	stream := &DebridStream{
		torrent: opts.Torrent,
		httpBaseStream: httpBaseStream{
			streamUrl: opts.StreamUrl,
			filepath:  filepath,
			BaseStream: BaseStream{
				manager:               m,
				logger:                m.Logger,
				clientId:              opts.ClientId,
				media:                 opts.Media,
				filename:              "",
				episode:               episode,
				episodeCollection:     episodeCollection,
				subtitleEventCache:    result.NewMap[string, *mkvparser.SubtitleEvent](),
				activeSubtitleStreams: result.NewMap[string, *SubtitleStream](),
			},
		},
		streamReadyCh: make(chan struct{}),
		onFailed:      opts.OnFailed,
	}

	go func() {
		m.loadStream(stream)
	}()

	return nil
}
