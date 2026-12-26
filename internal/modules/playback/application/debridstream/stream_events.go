package debridstream

// Garceslab Anime (automatic subtitle translation, docs/features/subtitle-translation-implementation.md):
// the stream start's events on the server's event bus (never the link) and the translation state
// of the file that goes with the external player link.

import (
	"context"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/playback/domain"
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

// subtitleTranslation returns the translation state of the stream's file for the link payload,
// or nil (no port, no answer within subtitleStatusTimeout).
func (r *Repository) subtitleTranslation(ctx context.Context, req subtranslate.FileRequest) any {
	f := r.subtitleStatus.Load()
	if f == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, r.tune.subtitleStatusTimeout())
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

// OCRTrigger asks for the OCR of a starting file's image subtitles when the subtitles the profile
// wants are only images (#100 §5.3 step 1): it reads the file's header in the background and
// decides (nil: no OCR on this server).
type OCRTrigger func(ctx context.Context, start playback.StreamEvent, file domain.OCRFile, link string, preferred []string)

// SetOCRTrigger sets the OCR trigger.
func (r *Repository) SetOCRTrigger(t OCRTrigger) {
	if t == nil {
		r.ocrTrigger.Store(nil)
		return
	}
	r.ocrTrigger.Store(&t)
}

// requestOCR runs the trigger for a starting file, with the profile's preferred subtitle languages.
func (r *Repository) requestOCR(ctx context.Context, start playback.StreamEvent, file domain.OCRFile, link string) {
	t := r.ocrTrigger.Load()
	if t == nil || !file.Valid() || link == "" {
		return
	}
	(*t)(ctx, start, file, link, r.trackPreference(ctx, nil).Subtitles)
}
