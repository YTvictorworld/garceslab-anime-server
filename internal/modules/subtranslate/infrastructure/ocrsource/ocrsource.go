// Package ocrsource adds the playback module's OCR text tracks of image subtitles (#100 §5.4) to
// the translation's file reader: a ready OCR track is one more text track of the file (SubRip, in
// its language), so the translation picks and reads it like any English or French text track.
package ocrsource

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/domain"
	"seanime/internal/modules/subtranslate/domain/srt"
)

// TrackBase is added to an OCR track's image track number to give its number here: far above any
// Matroska track number, so it never clashes with the file's own tracks.
const TrackBase = 1_000_000

// Inner is the file reader the OCR tracks are added to.
type Inner interface {
	application.Extractor
	application.QuickTracks
}

// Source is Inner with the file's ready OCR tracks.
type Source struct {
	inner Inner
	ocr   playback.OCRTracks
}

// New wraps inner; with ocr nil it is inner unchanged.
func New(inner Inner, ocr playback.OCRTracks) *Source { return &Source{inner: inner, ocr: ocr} }

func ref(f domain.FileRef) playback.OCRFileRef {
	return playback.OCRFileRef{Provider: f.Provider, InfoHash: f.InfoHash, FileID: f.FileID}
}

// languageKey is the translation's language key of an OCR track's ISO 639-2 tag.
func languageKey(tag string) string {
	switch strings.ToLower(tag) {
	case "eng":
		return "en"
	case "fre", "fra":
		return "fr"
	case "spa":
		return "es"
	}
	return ""
}

func (s *Source) ocrTracks(f domain.FileRef) []domain.Track {
	if s.ocr == nil {
		return nil
	}
	var out []domain.Track
	for _, t := range s.ocr.ReadyTracks(ref(f)) {
		key := languageKey(t.Language)
		if key == "" || t.Track <= 0 || t.Track >= TrackBase {
			continue
		}
		out = append(out, domain.Track{Number: TrackBase + int(t.Track), Codec: domain.CodecSRT, Languages: []string{key}, Name: t.Name})
	}
	return out
}

// Tracks implements application.Extractor: the file's tracks, then its ready OCR tracks.
func (s *Source) Tracks(ctx context.Context, f domain.FileRef) (application.FileTracks, error) {
	out, err := s.inner.Tracks(ctx, f)
	if err != nil {
		return out, err
	}
	out.Tracks = append(out.Tracks, s.ocrTracks(f)...)
	return out, nil
}

// CachedTracks implements application.QuickTracks the same way.
func (s *Source) CachedTracks(ctx context.Context, f domain.FileRef) ([]domain.Track, bool) {
	tracks, ok := s.inner.CachedTracks(ctx, f)
	if !ok {
		return nil, false
	}
	return append(tracks, s.ocrTracks(f)...), true
}

// Lines implements application.Extractor: an OCR track's lines come from its SRT, all at once
// (it is small and already on disk); the file's own tracks from the file.
func (s *Source) Lines(ctx context.Context, f domain.FileRef, track int, focus time.Duration, emit func([]domain.Line) error) error {
	if track <= TrackBase {
		return s.inner.Lines(ctx, f, track, focus, emit)
	}
	if s.ocr == nil {
		return fmt.Errorf("%w: no OCR", application.ErrUnreadable)
	}
	text, ok := s.ocr.ReadySRT(ref(f), int64(track-TrackBase))
	if !ok || len(bytes.TrimSpace(text)) == 0 {
		// Not recognised (yet), or an empty track being run again: not a format error to retry.
		return fmt.Errorf("%w: OCR track %d", application.ErrSourceNotReady, track-TrackBase)
	}
	file, err := srt.Parse(text)
	if err != nil {
		return fmt.Errorf("%w: OCR track: %v", application.ErrSourceFormat, err)
	}
	lines := make([]domain.Line, 0, len(file.Cues))
	for i, c := range file.Cues {
		end := c.End
		if end <= c.Start {
			end = c.Start + 3*time.Second
		}
		lines = append(lines, domain.Line{ReadOrder: i, Start: c.Start, End: end, Text: c.Text})
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].Start < lines[j].Start })
	if len(lines) == 0 {
		return nil
	}
	return emit(lines)
}
