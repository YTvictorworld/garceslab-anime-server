package ocr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"seanime/internal/modules/playback/application/ocrtracks"
	"seanime/internal/modules/playback/domain"
)

// Input is how a job reads its file: a fresh reader of the file, and the PGS track's number.
type Input struct {
	Open  func() (io.ReadSeekCloser, error)
	Track uint8
}

// Engine recognises a prepared image (Tesseract).
type Engine interface {
	Recognize(ctx context.Context, png []byte, lang string) (string, error)
}

// Recognizer is the OCR pipeline (plan §5.3 steps 2–5): read the track, skip signs, prepare each
// bitmap, recognise it once per identical bitmap, keep the confident lines.
type Recognizer struct {
	Engine Engine
	// BytesPerSecond paces the file's reading (0: ReadPace).
	BytesPerSecond int64
}

// ReadPace is how fast a track's file is read: a background read beside the viewer's stream.
const ReadPace = 6 << 20

var _ ocrtracks.Recognizer = (*Recognizer)(nil)

// Run implements ocrtracks.Recognizer.
func (r *Recognizer) Run(ctx context.Context, job ocrtracks.Job, wait func(context.Context) error, progress func([]domain.OCRCue, ocrtracks.Stats)) error {
	in, ok := job.Input.(Input)
	if !ok || in.Open == nil {
		return errors.New("ocr: no file to read")
	}
	f, err := in.Open()
	if err != nil {
		return fmt.Errorf("ocr: open the file: %w", err)
	}
	defer f.Close()
	pace := r.BytesPerSecond
	if pace <= 0 {
		pace = ReadPace
	}
	rs := newPacedReader(ctx, f, pace)

	var cues []domain.OCRCue
	var stats ocrtracks.Stats
	seen := map[[32]byte]string{} // identical bitmaps are recognised once
	err = ReadTrack(ctx, rs, in.Track, job.From, func(ev ImageEvent) error {
		prep, err := Prepare(ev.Image)
		if err != nil || prep.Empty {
			stats.Dropped++
			return nil
		}
		ev.UnusualColour = prep.UnusualColour
		if domain.SignLike(ev.ImageSubtitleEvent) {
			stats.Skipped++
			return nil
		}
		text, ok := seen[prep.Hash]
		if !ok {
			if err := wait(ctx); err != nil {
				return err
			}
			tsv, err := r.Engine.Recognize(ctx, prep.PNG, job.Lang)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				stats.Dropped++ // one image that couldn't be read (a time limit): the rest goes on
				return nil
			}
			var dropped int
			text, dropped = domain.KeepOCRLines(domain.ParseTesseractTSV(tsv))
			stats.Dropped += dropped
			seen[prep.Hash] = text
		}
		if text == "" {
			return nil
		}
		if len(cues) >= domain.OCRMaxCues {
			return errTrackFull
		}
		top := ev.CanvasHeight > 0 && ev.Y+ev.Height <= ev.CanvasHeight/2
		cues = append(cues, domain.OCRCue{Start: ev.Start, End: ev.End, Text: text, Top: top})
		stats.Kept++
		progress(cues, stats)
		return nil
	})
	progress(cues, stats)
	if errors.Is(err, errTrackFull) {
		return nil // the rest of the track is left out (domain.OCRMaxCues)
	}
	return err
}

// errTrackFull ends a track's reading at domain.OCRMaxCues lines.
var errTrackFull = errors.New("ocr: the track has the most lines kept")

// pacedReader reads at most rate bytes a second (a background read never takes the viewer's
// bandwidth); seeking is free.
type pacedReader struct {
	ctx   context.Context
	r     io.ReadSeeker
	rate  int64
	start time.Time
	read  int64
}

func newPacedReader(ctx context.Context, r io.ReadSeeker, rate int64) *pacedReader {
	return &pacedReader{ctx: ctx, r: r, rate: rate, start: time.Now()}
}

func (p *pacedReader) Read(b []byte) (int, error) {
	if max := p.rate / 4; int64(len(b)) > max && max > 0 {
		b = b[:max]
	}
	due := time.Duration(float64(p.read) / float64(p.rate) * float64(time.Second))
	if wait := due - time.Since(p.start); wait > 0 {
		t := time.NewTimer(wait)
		select {
		case <-p.ctx.Done():
			t.Stop()
			return 0, p.ctx.Err()
		case <-t.C:
		}
	}
	n, err := p.r.Read(b)
	p.read += int64(n)
	return n, err
}

func (p *pacedReader) Seek(offset int64, whence int) (int64, error) {
	return p.r.Seek(offset, whence)
}
