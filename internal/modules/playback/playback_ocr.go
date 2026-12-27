package playback

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"seanime/internal/events"
	"seanime/internal/modules/playback/application/ocrtracks"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/playback/domain"
	mkvparser "seanime/internal/modules/playback/infrastructure/matroska"
	"seanime/internal/modules/playback/infrastructure/ocr"
	playbacksqlite "seanime/internal/modules/playback/infrastructure/sqlite"
	"seanime/internal/shared/eventbus"
	"seanime/internal/util"
	httputil "seanime/internal/util/http"

	"github.com/rs/zerolog"
)

// The OCR of image subtitles (#100, plan §5): a starting file whose wanted subtitles are only
// images gets a text track, recognised in the background by Tesseract; players list it and
// translation reads it. Its tracks live in seanime.db (ocr_tracks) and <data>/playback-ocr.

type playbackOCR struct {
	svc         *ocrtracks.Service
	engine      *ocr.Tesseract
	thermometer atomic.Pointer[ocrtracks.Thermometer]
	logger      *zerolog.Logger

	availMu   sync.Mutex
	available map[string]error // tesseract per language, checked once

	startsMu sync.Mutex
	starts   map[string]playback.StreamEvent // file key → the last start that asked (the ready event's)
	noOCR    map[string]bool                 // file + subtitle preference keys whose header showed no OCR is needed (bounded)
	publish  func(playback.OCRTrackReadyEvent)
}

// ocrDir is the OCR tracks' folder: <data>/playback-ocr, next to the track probe's cache.
func ocrDir(trackProbeCacheDir string) string {
	if trackProbeCacheDir == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(trackProbeCacheDir), "playback-ocr")
}

func newPlaybackOCR(deps Deps) *playbackOCR {
	dir := ocrDir(deps.TrackProbeCacheDir)
	if deps.Database == nil || deps.Database.Handle() == nil || dir == "" {
		return nil
	}
	logger := deps.Logger
	if logger == nil {
		logger = new(zerolog.Nop())
	}
	o := &playbackOCR{engine: &ocr.Tesseract{}, logger: logger, available: map[string]error{}, starts: map[string]playback.StreamEvent{}}
	if deps.Bus != nil {
		topic := eventbus.NewTopic[playback.OCRTrackReadyEvent](playback.OCRTrackReadyTopic)
		o.publish = func(ev playback.OCRTrackReadyEvent) { eventbus.Publish(deps.Bus, topic, ev) }
	}
	ws := deps.PlayerWSEventManager
	store := playbacksqlite.NewOCRStore(deps.Database.Handle().Gorm(), dir, 0)
	if err := store.Recover(); err != nil {
		logger.Warn().Err(err).Msg("playback: Couldn't clear the OCR tracks left by the last stop")
	}
	o.svc = ocrtracks.New(ocrtracks.Options{
		Store:      store,
		Recognizer: &ocr.Recognizer{Engine: o.engine},
		Thermometer: func() ocrtracks.Thermometer {
			if t := o.thermometer.Load(); t != nil {
				return *t
			}
			return nil
		},
		Changed: func(f domain.OCRFile, track int64, st domain.OCRState) {
			if ws != nil {
				ws.SendEvent(events.PlaybackOCR, map[string]any{"fileKey": f.Key(), "track": track,
					"id": domain.OCRTrackID(track), "state": st})
			}
			o.stateChanged(f, track, st)
		},
		Logger: ocrLogger{logger},
	})
	return o
}

// ready reports whether tesseract runs here with the language's data (checked once per language:
// a server without it, a development machine, simply has no OCR).
func (o *playbackOCR) ready(lang string) bool {
	o.availMu.Lock()
	defer o.availMu.Unlock()
	err, ok := o.available[lang]
	if !ok {
		err = o.engine.Available(context.Background(), lang)
		o.available[lang] = err
		if err != nil {
			o.logger.Info().Err(err).Str("lang", lang).Msg("playback: No OCR of image subtitles in this language")
		}
	}
	return err == nil
}

// stateChanged follows a track's state: a ready one is announced, a failed one is forgotten (its
// start is no longer kept for the ready event).
func (o *playbackOCR) stateChanged(f domain.OCRFile, track int64, st domain.OCRState) {
	switch st {
	case domain.OCRReady:
		if o.hasLines(f, track) {
			o.announceReady(f, track) // a track with no line kept isn't translated
		} else {
			o.forgetStart(f)
		}
	case domain.OCRFailed:
		o.forgetStart(f)
	}
}

// hasLines reports whether a ready track kept at least one line.
func (o *playbackOCR) hasLines(f domain.OCRFile, track int64) bool {
	for _, r := range o.svc.Tracks(f) {
		if r.Track == track {
			return r.Usable() && r.Stats.Kept > 0
		}
	}
	return false
}

func (o *playbackOCR) forgetStart(f domain.OCRFile) {
	o.startsMu.Lock()
	delete(o.starts, f.Key())
	o.startsMu.Unlock()
}

// announceReady tells the other modules (the translation) that a track is ready, with the start
// that asked for it.
func (o *playbackOCR) announceReady(f domain.OCRFile, track int64) {
	o.startsMu.Lock()
	start, ok := o.starts[f.Key()]
	delete(o.starts, f.Key())
	o.startsMu.Unlock()
	if ok && o.publish != nil {
		o.publish(playback.OCRTrackReadyEvent{Stream: start, Track: track})
	}
}

// trigger reads a starting file's header in the background and asks for the OCR of its image
// track when the wanted subtitles are only images (plan §5.3 step 1).
func (o *playbackOCR) trigger(_ context.Context, start playback.StreamEvent, file domain.OCRFile, link string, preferred []string) {
	// A file already recognised, or whose OCR failed lately (it waits before another try), or whose
	// header showed no OCR is needed, isn't read again.
	if o.svc.Settled(file) || o.knownNoOCR(file, preferred) {
		return
	}
	go func() {
		defer util.HandlePanicInModuleThen("playback/ocr-trigger", func() {})
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		r, err := httputil.NewLazyHttpReadSeekerFromURLWithHeaders(link, nil)
		if err != nil {
			return
		}
		defer r.Close()
		md := mkvparser.NewMetadataParser(r, o.logger).GetMetadata(ctx)
		if md == nil || md.Error != nil {
			return
		}
		src := domain.DescribeSource(mkvparser.SourceHeader(md, 0))
		sub, ok := domain.NeedsOCR(src.Subtitles, preferred, domain.DefaultOCRTranslatable())
		if !ok {
			o.markNoOCR(file, preferred)
			return
		}
		lang, _ := domain.OCRLanguage(sub.Language)
		if !o.ready(lang) {
			o.markNoOCR(file, preferred)
			return
		}
		// Only files sent to the OCR are remembered (until their track is announced).
		o.startsMu.Lock()
		o.starts[file.Key()] = start
		o.startsMu.Unlock()
		open := func() (io.ReadSeekCloser, error) { return httputil.NewLazyHttpReadSeekerFromURLWithHeaders(link, nil) }
		// Not queued (refused, waiting after a failure, or already ready): nothing will announce
		// it, so its start isn't kept.
		if st, err := o.enqueue(file, sub.Track, lang, open, ""); err != nil || st != domain.OCRWorking {
			o.forgetStart(file)
		}
	}()
}

// noOCRMax bounds the files remembered as not needing OCR (the memory is cleared past it).
const noOCRMax = 4096

// noOCRKey is a file with the subtitle languages a profile prefers: whether a file needs OCR
// depends on both (domain.NeedsOCR), so another profile's start reads the header again.
func noOCRKey(file domain.OCRFile, preferred []string) string {
	langs := make([]string, 0, len(preferred))
	for _, p := range preferred {
		if l, ok := domain.OCRLanguage(p); ok {
			langs = append(langs, l)
		} else {
			langs = append(langs, strings.ToLower(strings.TrimSpace(p)))
		}
	}
	return file.Key() + "|" + strings.Join(langs, ",")
}

func (o *playbackOCR) knownNoOCR(file domain.OCRFile, preferred []string) bool {
	o.startsMu.Lock()
	defer o.startsMu.Unlock()
	return o.noOCR[noOCRKey(file, preferred)]
}

func (o *playbackOCR) markNoOCR(file domain.OCRFile, preferred []string) {
	o.startsMu.Lock()
	defer o.startsMu.Unlock()
	if o.noOCR == nil || len(o.noOCR) >= noOCRMax {
		o.noOCR = map[string]bool{}
	}
	o.noOCR[noOCRKey(file, preferred)] = true
}

func (o *playbackOCR) enqueue(file domain.OCRFile, track int64, lang string, open func() (io.ReadSeekCloser, error), owner string) (domain.OCRState, error) {
	if !domain.OCRTrackSupported(track) {
		return "", ocrtracks.ErrTrackNumber // never narrowed to another track's number
	}
	return o.svc.Enqueue(ocrtracks.Job{File: file, Track: track, Lang: lang, Input: ocr.Input{Open: open, Track: uint8(track)}}, owner)
}

// ocrLogger writes one line per recognised track.
type ocrLogger struct{ log *zerolog.Logger }

func (l ocrLogger) OCRDone(job ocrtracks.Job, st ocrtracks.Stats, took time.Duration, err error) {
	ev := l.log.Info()
	if err != nil {
		ev = l.log.Warn().Err(err)
	}
	ev.Str("file", job.File.Key()).Int64("track", job.Track).Str("lang", job.Lang).
		Int("kept", st.Kept).Int("dropped", st.Dropped).Int("skipped", st.Skipped).
		Dur("took", took).Msg("playback: OCR of an image subtitle track")
}

// ReadyTracks implements playback.OCRTracks.
func (o *playbackOCR) ReadyTracks(f playback.OCRFileRef) []playback.OCRTrackInfo {
	var out []playback.OCRTrackInfo
	for _, r := range o.svc.Tracks(domain.OCRFile(f)) {
		if r.Usable() && r.Stats.Kept > 0 {
			out = append(out, playback.OCRTrackInfo{Track: r.Track, Language: domain.OCRTrackLanguage(r.Lang), Name: domain.OCRTrackName(r.Lang)})
		}
	}
	return out
}

// ReadySRT implements playback.OCRTracks.
func (o *playbackOCR) ReadySRT(f playback.OCRFileRef, track int64) ([]byte, bool) {
	if !o.hasLines(domain.OCRFile(f), track) {
		return nil, false // not ready, or ready with nothing in it (being run again)
	}
	srt, state, err := o.svc.SRT(domain.OCRFile(f), track)
	if err != nil || state != domain.OCRReady {
		return nil, false
	}
	return srt, true
}

// OCRTracks is the module's ready OCR tracks, for the subtitle translation (nil without OCR).
func (m *Module) OCRTracks() playback.OCRTracks {
	if m.ocr == nil {
		return nil
	}
	return m.ocr
}
