package torrentstream

import (
	"seanime/internal/mediacore"
	"seanime/internal/player"
)

type (
	playback struct {
		// Stores the video duration returned by the player
		// When this is greater than 0, the video is considered to be playing
		currentVideoDuration int
	}
)

func (r *Repository) resetPreloadFlag() {
	settings, ok := r.settings.Get()
	if !ok {
		r.shouldPreloadStream.Store(false)
		return
	}
	r.shouldPreloadStream.Store(settings.PreloadNextStream)
}

func (r *Repository) listenToMediacoreEvents() {
	if r.mediacoreCoordinator == nil {
		return
	}
	r.mediacoreCoordinator.Unsubscribe("torrentstream")
	r.logger.Trace().Msg("torrentstream: Subscribing to mediacore events")
	subscriber := r.mediacoreCoordinator.Subscribe("torrentstream")

	go func(sub *mediacore.Subscriber) {
		defer func() {
			r.logger.Trace().Msg("torrentstream: Stopping mediacore listener")
		}()
		for e := range sub.Events() {
			key := e.GetSessionKey()

			playbackState, ok := r.mediacoreCoordinator.GetActivePlaybackState()
			if !ok || playbackState.PlaybackInfo.PlaybackType != player.PlaybackTypeTorrent {
				continue
			}

			playbackID, clientID, ok := r.directStreamManager.GetCurrentPlaybackIdentity()
			if !ok {
				continue
			}
			if clientID != "" && key.ClientID != "" && key.ClientID != clientID {
				continue
			}
			if playbackID != "" && key.PlaybackID != "" && key.PlaybackID != playbackID {
				continue
			}

			switch event := e.(type) {
			case *player.PlaybackLoadedEvent:
				r.logger.Debug().Msg("torrentstream: PlaybackLoaded event received")
				r.playback.currentVideoDuration = 0
				r.resetPreloadFlag()
			case *player.LoadedMetadataEvent:
				go func() {
					if r.client.currentFile.IsPresent() && r.playback.currentVideoDuration == 0 {
						if event.Duration > 0 {
							r.logger.Debug().Msg("torrentstream: Media player started playing the video, sending event")
							r.sendStateEvent(eventTorrentStartedPlaying)
							r.playback.currentVideoDuration = int(event.Duration)
							r.resetPreloadFlag()
						}
					}
				}()
			case *player.StatusEvent:
				if event.Duration > 0 && event.CurrentTime/event.Duration >= 0.5 && r.shouldPreloadStream.Load() {
					r.shouldPreloadStream.Store(false)
					r.sendStateEvent(eventPreloadNextStream)
				}
			case *player.TerminatedEvent:
				r.logger.Debug().Msg("torrentstream: Playback terminated event received")
				r.playback.currentVideoDuration = 0
			}
		}
	}(subscriber)
}
