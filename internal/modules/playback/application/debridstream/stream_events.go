package debridstream

// Garceslab Anime (automatic subtitle translation, docs/features/subtitle-translation-implementation.md):
// the stream start's events on the server's event bus (never the link) and the translation state
// of the file that goes with the external player link.

import (
	"context"
	"seanime/internal/events"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/playback/domain"
	subtranslate "seanime/internal/modules/subtranslate/contracts"
	"seanime/internal/shared/eventbus"
	"sync"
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
// player adds the translated track. The wait ends early when the stream stops (stop is closed:
// the slot was replaced by the device's next stream or cancelled) or the repository closes; then
// nothing is sent, and the translation module, seeing the cancelled context, doesn't make the
// device watch this file again. Nothing is sent without the port, a client or an answer.
func (r *Repository) sendNativeSubtitleTranslation(stop <-chan struct{}, req subtranslate.FileRequest) {
	if req.ClientID == "" || r.subtitleStatus.Load() == nil {
		return
	}
	bg := r.background()
	if !bg.add() {
		return // closed
	}
	limit := r.tune.nativeSubtitleStatusTimeout()
	ctx, cancel := context.WithTimeout(bg.ctx, limit)
	go func() {
		defer bg.wg.Done()
		defer cancel()
		defer func() {
			if recover() != nil {
				r.logger.Warn().Msg("debridstream: Sending the subtitle translation state panicked")
			}
		}()
		go func() {
			select {
			case <-stop:
				cancel()
			case <-ctx.Done():
			}
		}()
		st := r.subtitleTranslationWithin(ctx, req, limit)
		if st == nil || ctx.Err() != nil {
			return
		}
		r.wsEventManager.SendEventTo(req.ClientID, events.NativePlayerSubtitleTranslation, NativePlayerSubtitleTranslationPayload{
			MediaId: req.MediaID, EpisodeNumber: req.Episode, SubtitleTranslation: st,
		})
	}()
}

// backgroundWork is the repository's background work that outlives a start (the translation
// state of the browser's player): Close cancels it and waits for it.
type backgroundWork struct {
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	// mu orders add against close: no work is added once Close started waiting.
	mu     sync.Mutex
	closed bool
}

// add counts a new piece of work, or reports false once closed.
func (b *backgroundWork) add() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return false
	}
	b.wg.Add(1)
	return true
}

// background returns the repository's background work (made on first use: tests build the
// repository without NewRepository).
func (r *Repository) background() *backgroundWork {
	r.bgOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		r.bg = &backgroundWork{ctx: ctx, cancel: cancel}
	})
	return r.bg
}

// Close stops the repository's background work and waits for it (at most until ctx ends).
func (r *Repository) Close(ctx context.Context) {
	bg := r.background()
	bg.mu.Lock()
	bg.closed = true
	bg.mu.Unlock()
	bg.cancel()
	done := make(chan struct{})
	go func() {
		bg.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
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

// announceSubtitleTranslation is called at the end of a successful start in a browser player: the
// player learns the file's translation (sendNativeSubtitleTranslation), until the stream stops.
// One call per player branch that plays in the browser.
func (s *StreamManager) announceSubtitleTranslation(slot *streamSlot, opts *StartStreamOptions, profileID int64, file playback.StreamEvent, fileID, filePath string) {
	s.repository.sendNativeSubtitleTranslation(slot.done(), subtranslate.FileRequest{
		ProfileID: profileID, ClientID: opts.ClientId, Provider: file.Provider,
		InfoHash: file.InfoHash, FileID: fileID, FilePath: filePath,
		MediaID: opts.MediaId, Episode: opts.EpisodeNumber, Position: -1,
	})
}
