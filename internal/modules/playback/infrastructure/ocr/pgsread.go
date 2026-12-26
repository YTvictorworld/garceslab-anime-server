// Package ocr turns an image subtitle track (PGS) into text with Tesseract (plan #100, §5.3):
// it reads the track's display sets from the file, prepares each bitmap (black text on white,
// ×2), and recognises it with the tesseract command, one image at a time, low priority.
package ocr

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"time"

	"seanime/internal/matroska"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/pgs"
)

// ImageEvent is a decoded display set of the track and its bitmap (nil for a display set whose
// image couldn't be decoded).
type ImageEvent struct {
	domain.ImageSubtitleEvent
	Image image.Image
}

// maxTrackEvents bounds the display sets read from one track (a 24-minute episode has 300–400;
// a crafted file can't make the worker run for ever).
const maxTrackEvents = 20_000

// ReadTrack reads the display sets of the PGS track (its Matroska track number) from r and calls
// emit for each one with its start, end, position and bitmap. It starts at the cluster at or after
// byte from (where the viewer is: those lines come first), reads to the end, then reads the part
// before (plan §5.3 step 2). The decoder is the hardened internal/pgs one (caps on sizes and
// objects); a malformed display set is skipped.
func ReadTrack(ctx context.Context, r io.ReadSeeker, track uint8, from int64, emit func(ImageEvent) error) error {
	if track == 0 || track > 64 {
		return fmt.Errorf("ocr: track %d", track)
	}
	events := 0
	if from > 0 {
		cluster, err := findCluster(r, from)
		if err == nil {
			if err := readTrackRange(ctx, r, track, cluster, -1, &events, emit); err != nil {
				return err
			}
			return readTrackRange(ctx, r, track, 0, cluster, &events, emit)
		}
		if !errors.Is(err, io.EOF) {
			return err
		}
	}
	return readTrackRange(ctx, r, track, 0, -1, &events, emit)
}

// readTrackRange reads the track's display sets from byte start (0: the file's start, else a
// cluster) up to byte stop (-1: the end).
func readTrackRange(ctx context.Context, r io.ReadSeeker, track uint8, start, stop int64, events *int, emit func(ImageEvent) error) error {
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return err
	}
	demuxer, err := matroska.NewDemuxer(r, matroska.IDSegmentInfo)
	if err != nil {
		return fmt.Errorf("ocr: open the file: %w", err)
	}
	defer demuxer.Close()
	demuxer.SetTrackMask(^(uint64(1) << (track - 1)))

	dec := pgs.NewPgsDecoder()
	var pending *ImageEvent // shown until the next display set
	flush := func(end time.Duration) error {
		if pending == nil {
			return nil
		}
		ev := *pending
		pending = nil
		if end > ev.Start {
			ev.End = end
		}
		if ev.End <= ev.Start {
			ev.End = ev.Start + 5*time.Second // a display set without an end: a few seconds
		}
		return emit(ev)
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		packet, err := demuxer.ReadPacket()
		if errors.Is(err, io.EOF) {
			return flush(0)
		}
		if err != nil {
			return fmt.Errorf("ocr: read the track: %w", err)
		}
		if packet.Track != track {
			continue
		}
		if stop >= 0 && int64(packet.FilePos) >= stop {
			return flush(time.Duration(packet.StartTime))
		}
		start := time.Duration(packet.StartTime)
		img, derr := dec.DecodePacket(packet.Data)
		// Any display set ends the one shown before it.
		if err := flush(start); err != nil {
			return err
		}
		if derr != nil || dec.IsClearCommand() {
			continue
		}
		comp := dec.GetCurrentComposition()
		if comp == nil || len(comp.Objects) == 0 || img == nil {
			continue
		}
		*events++
		if *events > maxTrackEvents {
			return fmt.Errorf("ocr: over %d display sets in one track", maxTrackEvents)
		}
		b := img.Bounds()
		obj := comp.Objects[0]
		ev := ImageEvent{Image: img}
		ev.Start = start
		if packet.EndTime > packet.StartTime {
			ev.End = time.Duration(packet.EndTime)
		}
		ev.Objects = len(comp.Objects)
		ev.X, ev.Y, ev.Width, ev.Height = int(obj.X), int(obj.Y), b.Dx(), b.Dy()
		ev.CanvasWidth, ev.CanvasHeight = int(comp.Width), int(comp.Height)
		pending = &ev
	}
}

// clusterID is the Matroska Cluster element's ID.
const clusterID = "\x1F\x43\xB6\x75"

// findCluster returns the position of the first Cluster element at or after byte from (io.EOF:
// none). It reads at most 32 MiB.
func findCluster(r io.ReadSeeker, from int64) (int64, error) {
	if _, err := r.Seek(from, io.SeekStart); err != nil {
		return 0, err
	}
	const chunk = 256 << 10
	buf := make([]byte, chunk+len(clusterID)-1)
	pos, carry := from, 0
	for read := 0; read < 32<<20; {
		n, err := io.ReadFull(r, buf[carry:])
		if n == 0 {
			if err == nil || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return 0, io.EOF
			}
			return 0, err
		}
		data := buf[:carry+n]
		for i := 0; i+len(clusterID) <= len(data); i++ {
			if data[i] == clusterID[0] && data[i+1] == clusterID[1] && data[i+2] == clusterID[2] && data[i+3] == clusterID[3] {
				return pos - int64(carry) + int64(i), nil
			}
		}
		read += n
		carry = min(len(clusterID)-1, len(data))
		copy(buf, data[len(data)-carry:])
		pos += int64(n)
		if err != nil {
			return 0, io.EOF
		}
	}
	return 0, io.EOF
}
