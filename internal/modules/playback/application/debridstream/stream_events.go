package debridstream

// Garceslab Anime (automatic subtitle translation, docs/features/subtitle-translation-implementation.md):
// the stream start's events on the server's event bus (never the link) and the translation state
// of the file that goes with the external player link.

import (
	"context"
	"seanime/internal/events"
	playback "seanime/internal/modules/playback/contracts"
	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/shared/eventbus"
	"time"
)

// SubtitleStatusFunc returns the translation state of a file for its stream link (the subtitle
// translation module's Service.StreamStatus, wired by internal/host).
type SubtitleStatusFunc func(ctx context.Context, req subtranslate.FileRequest) subtranslate.JobStatus

// subtitleStatusTimeout bounds how long the link waits for the translation state (it may read
// the file's header); past it the state is left out.
const subtitleStatusTimeout = 3 * time.Second

// SetSubtitleStatus sets where the external player link gets the file's translation state (nil:
// left out).
func (r *Repository) SetSubtitleStatus(f SubtitleStatusFunc) {
	if f == nil {
		r.subtitleStatus.Store(nil)
		return
	}
	r.subtitleStatus.Store(&f)
}

// nativeSubtitleStatusTimeout bounds how long the browser's player is told about the file's
// translation after its stream started (nothing waits for it: playback has already begun). It is
// the same limit as the translation module's own start of the job on the "ready" event.
const nativeSubtitleStatusTimeout = 2 * time.Minute

// NativePlayerSubtitleTranslationPayload is the native-player-subtitle-translation event: the
// translation state of the file the browser's player (the built-in player) plays, which never sees
// the external player link payload. Only the client that started the stream receives it; it names
// the episode, so a late answer for an earlier episode is ignored. Never the link nor the debrid
// service: the state is subtranslate.JobStatus.
type NativePlayerSubtitleTranslationPayload struct {
	MediaId             int `json:"mediaId"`
	EpisodeNumber       int `json:"episodeNumber"`
	SubtitleTranslation any `json:"subtitleTranslation"`
}

// subtitleTranslation returns the translation state of the stream's file for the link payload,
// or nil (no port, no answer within subtitleStatusTimeout).
func (r *Repository) subtitleTranslation(ctx context.Context, req subtranslate.FileRequest) any {
	return r.subtitleTranslationWithin(ctx, req, r.tune.subtitleStatusTimeout())
}

// sendNativeSubtitleTranslation tells the browser's player that started the stream the file's
// translation state (in the background, bounded by nativeSubtitleStatusTimeout): with a job, the
// player adds the translated track. Nothing is sent without the port, a client or an answer.
func (r *Repository) sendNativeSubtitleTranslation(req subtranslate.FileRequest) {
	if req.ClientID == "" || r.subtitleStatus.Load() == nil {
		return
	}
	go func() {
		defer func() {
			if recover() != nil {
				r.logger.Warn().Msg("debridstream: Sending the subtitle translation state panicked")
			}
		}()
		st := r.subtitleTranslationWithin(context.Background(), req, r.tune.nativeSubtitleStatusTimeout())
		if st == nil {
			return
		}
		r.wsEventManager.SendEventTo(req.ClientID, events.NativePlayerSubtitleTranslation, NativePlayerSubtitleTranslationPayload{
			MediaId: req.MediaID, EpisodeNumber: req.Episode, SubtitleTranslation: st,
		})
	}()
}

// subtitleTranslationWithin is subtitleTranslation with its own time limit.
func (r *Repository) subtitleTranslationWithin(ctx context.Context, req subtranslate.FileRequest, limit time.Duration) any {
	f := r.subtitleStatus.Load()
	if f == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	ch := make(chan subtranslate.JobStatus, 1)
	go func() {
		defer func() {
			if recover() != nil {
				r.logger.Warn().Msg("debridstream: The subtitle translation state panicked")
			}
		}()
		ch <- (*f)(ctx, req)
	}()
	select {
	case st := <-ch:
		return st
	case <-ctx.Done():
		r.logger.Debug().Msg("debridstream: No subtitle translation state in time, the link goes without it")
		return nil
	}
}

// publishStream publishes a stream event of a start on the bus (nil bus: nothing).
func (r *Repository) publishStream(topic string, ev playback.StreamEvent) {
	if r.bus == nil {
		return
	}
	eventbus.Publish(r.bus, eventbus.NewTopic[playback.StreamEvent](topic), ev)
}
