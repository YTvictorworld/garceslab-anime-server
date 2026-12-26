// Package source reads a file's subtitles from the debrid service: the track list (the release's
// track probe cache first, then the file's header) and a track's lines (package extract), with a
// fresh link for every read (debrid links expire).
package source

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	debrid "seanime/internal/modules/debrid/contracts"
	releases "seanime/internal/modules/releases/contracts"
	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/modules/subtranslate/domain/lang"
	"seanime/internal/modules/subtranslate/infrastructure/extract"
)

// ErrNoLinker: the debrid service can't give a link to a cached file without starting a stream
// (only TorBox can today).
var ErrNoLinker = errors.New("the debrid service can't read files ahead of time")

// Provider returns the debrid service in use.
type Provider func() (debrid.Provider, error)

// Source implements application.Extractor and application.QuickTracks.
type Source struct {
	provider Provider
	x        *extract.Extractor
	cache    releases.TrackProbeCache

	mu      sync.Mutex
	headers map[string]*extract.Header
	order   []string
}

var (
	_ application.Extractor   = (*Source)(nil)
	_ application.QuickTracks = (*Source)(nil)
)

// New builds the source. cache may be nil.
func New(provider Provider, x *extract.Extractor, cache releases.TrackProbeCache) *Source {
	return &Source{provider: provider, x: x, cache: cache, headers: map[string]*extract.Header{}}
}

// link opens a fresh link to the file (released when the read ends; the debrid item is removed
// again if this call added it).
func (s *Source) link(f domain.FileRef) extract.Link {
	return func(ctx context.Context) (string, func(), error) {
		if s.provider == nil {
			return "", nil, ErrNoLinker
		}
		p, err := s.provider()
		if err != nil {
			return "", nil, err
		}
		linker, ok := p.(debrid.CachedFileLinker)
		if !ok {
			return "", nil, ErrNoLinker
		}
		l, err := linker.CachedFileLink(ctx, debrid.CachedFileLinkOptions{InfoHash: f.InfoHash, FileId: f.FileID})
		if err != nil {
			return "", nil, err
		}
		release := func() {
			if l.Release != nil {
				l.Release(false)
			}
		}
		return l.URL, release, nil
	}
}

func (s *Source) header(ctx context.Context, f domain.FileRef) (*extract.Header, error) {
	key := f.Key()
	s.mu.Lock()
	h := s.headers[key]
	s.mu.Unlock()
	if h != nil {
		return h, nil
	}
	h, err := s.x.Header(ctx, s.link(f))
	if err != nil {
		return nil, classify(err)
	}
	s.mu.Lock()
	if _, ok := s.headers[key]; !ok {
		s.headers[key] = h
		s.order = append(s.order, key)
		for len(s.order) > 64 {
			delete(s.headers, s.order[0])
			s.order = s.order[1:]
		}
	}
	s.mu.Unlock()
	return h, nil
}

// TrackLanguages are the canonical keys of a track's language tag, IETF tag and name.
func TrackLanguages(language, ietf, name string) []string {
	var out []string
	add := func(k string) {
		if k == "" || k == "und" {
			return
		}
		for _, o := range out {
			if o == k {
				return
			}
		}
		out = append(out, k)
	}
	if ietf != "" {
		add(lang.BaseKey(ietf))
	}
	if language != "" {
		add(lang.BaseKey(language))
	}
	for _, w := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return r == ' ' || r == '(' || r == ')' || r == '[' || r == ']' || r == '-' || r == ',' || r == '/'
	}) {
		if len([]rune(w)) < 4 {
			continue
		}
		if k := lang.BaseKey(w); k != w {
			add(k)
		}
	}
	return out
}

// Tracks implements application.Extractor.
func (s *Source) Tracks(ctx context.Context, f domain.FileRef) (application.FileTracks, error) {
	h, err := s.header(ctx, f)
	if err != nil {
		return application.FileTracks{}, err
	}
	out := application.FileTracks{Headers: map[int]string{}, Duration: h.Duration}
	for _, t := range h.Tracks {
		out.Tracks = append(out.Tracks, domain.Track{Number: int(t.Number), UID: t.UID, Codec: t.CodecID,
			Languages: TrackLanguages(t.Language, t.LanguageIETF, t.Name), Name: t.Name, Forced: t.Forced, Default: t.Default})
		out.Headers[int(t.Number)] = string(t.CodecPrivate)
	}
	for _, c := range h.Chapters {
		out.Chapters = append(out.Chapters, application.Chapter{Start: c.Start, End: c.End, Title: c.Title})
	}
	return out, nil
}

// Lines implements application.Extractor.
func (s *Source) Lines(ctx context.Context, f domain.FileRef, track int, focus time.Duration, emit func([]domain.Line) error) error {
	h, err := s.header(ctx, f)
	if err != nil {
		return err
	}
	emitted := 0
	err = s.x.Extract(ctx, s.link(f), h, uint64(track), focus, func(lines []domain.Line) error {
		emitted += len(lines)
		for i := range lines {
			// A block without any duration would never show: give it a reading time.
			if lines[i].End <= lines[i].Start {
				lines[i].End = lines[i].Start + 3*time.Second
			}
		}
		return emit(lines)
	})
	return lineError(err, emitted)
}

// lineError classifies a reading's error. Lines were read, then part of the track couldn't be
// parsed: a format problem at one place (ErrSourceFormat), not a file that can't be read at all.
// Corruption before any line, or an encoding this reader doesn't know, means the file's
// subtitles can't be read (ErrUnreadable: the job fails clearly).
func lineError(err error, emitted int) error {
	if err != nil && emitted > 0 && errors.Is(err, extract.ErrCorrupt) {
		return fmt.Errorf("%w: %v", application.ErrSourceFormat, err)
	}
	return classify(err)
}

// classify maps the extractor's errors to the application's: no subtitle index; a file that
// can't be read (retrying won't help); the rest are retried later.
func classify(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, extract.ErrNoCues):
		return application.ErrNoSubtitleIndex
	case errors.Is(err, extract.ErrNotMatroska), errors.Is(err, extract.ErrNoRange), errors.Is(err, extract.ErrTrackNotFound),
		errors.Is(err, extract.ErrUnsupportedCodec), errors.Is(err, extract.ErrUnsupportedEncoding), errors.Is(err, ErrNoLinker),
		errors.Is(err, extract.ErrCorrupt):
		return fmt.Errorf("%w: %v", application.ErrUnreadable, err)
	}
	return err
}

// CachedTracks implements application.QuickTracks with the release's track probe cache (the
// same key: provider | info hash | file path).
func (s *Source) CachedTracks(_ context.Context, f domain.FileRef) ([]domain.Track, bool) {
	if s.cache == nil {
		return nil, false
	}
	tr, ok := s.cache.Get(strings.ToLower(f.Provider) + "|" + strings.ToLower(f.InfoHash) + "|" + f.FilePath)
	if !ok || tr == nil || tr.NotMatroska {
		return nil, false
	}
	var out []domain.Track
	for _, t := range tr.Subtitles {
		if t.CodecID == "" {
			return nil, false // an old cache entry without codecs: read the header
		}
		out = append(out, domain.Track{Number: int(t.Number), Codec: t.CodecID, Languages: t.Languages, Name: t.Name, Forced: t.Forced})
	}
	return out, true
}
