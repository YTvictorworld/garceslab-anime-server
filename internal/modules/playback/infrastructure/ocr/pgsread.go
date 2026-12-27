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
//
// A read that ends before the file does (the service closing the connection, a CDN refusing it
// partway: the reader may report that as the file's end) is an error (ErrReadEndedEarly), never
// the end of the track.
func ReadTrack(ctx context.Context, r io.ReadSeeker, track uint8, from int64, emit func(ImageEvent) error) error {
	if !domain.OCRTrackSupported(int64(track)) {
		return fmt.Errorf("ocr: track %d", track)
	}
	size, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return fmt.Errorf("ocr: read the file's size: %w", err)
	}
	events := 0
	return readTrackFrom(r, from, func(start, stop int64) error {
		return readTrackRange(ctx, r, track, start, stop, size, &events, emit)
	})
}

// ErrReadEndedEarly: the file's data ended before its size (the read was cut short).
var ErrReadEndedEarly = errors.New("ocr: the file's read ended before its end")

// endSlack is how far before the file's size a read may end and still count as reaching the end
// (the demuxer stops at the last cluster; the index and tags after it are small): 5% of the file,
// at most 4 MiB.
func endSlack(size int64) int64 { return min(4<<20, size/20) }

// clusterTries is how many Cluster IDs found after the viewer's position are tried before the
// track is read from the file's start: the 4 bytes can appear inside other data.
const clusterTries = 8

// readTrackFrom reads from the first real cluster at or after from, then the part before. A
// match that isn't a cluster (errNotACluster: the data there doesn't parse as one, before any
// display set) is skipped for the next one, and after clusterTries, or none, the whole file is
// read from its start. Any other error (the link failing, the context ending) fails the read.
func readTrackFrom(r io.ReadSeeker, from int64, read func(start, stop int64) error) error {
	pos := from
	for try := 0; from > 0 && try < clusterTries; try++ {
		cluster, err := findCluster(r, pos)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		err = read(cluster, -1)
		if errors.Is(err, errNotACluster) {
			pos = cluster + 1 // not a cluster after all
			continue
		}
		if err != nil {
			return err
		}
		return read(0, cluster)
	}
	return read(0, -1)
}

// errNotACluster: the data at a position doesn't parse as a cluster (only ever for a position
// other than the file's start, before any display set was read from it).
var errNotACluster = errors.New("ocr: the file can't be read from this position")

// watchReader remembers the reader's own failures (the link, the context), so a parse error
// caused by one isn't taken for data that isn't a cluster.
type watchReader struct {
	r   io.ReadSeeker
	err error
	// pos is where the reader is, furthest how far it got (read or skipped to).
	pos, furthest int64
}

func (w *watchReader) Read(b []byte) (int, error) {
	n, err := w.r.Read(b)
	if err != nil && !errors.Is(err, io.EOF) {
		w.err = err
	}
	w.pos += int64(n)
	w.furthest = max(w.furthest, w.pos)
	return n, err
}

func (w *watchReader) Seek(offset int64, whence int) (int64, error) {
	n, err := w.r.Seek(offset, whence)
	if err != nil {
		w.err = err
	} else {
		w.pos = n
		w.furthest = max(w.furthest, n)
	}
	return n, err
}

// parseError is what a failure at byte start means: the reader's own failure as it is; else, from
// a position other than the file's start with nothing read from it yet, data that isn't a
// cluster; else the file's error.
func parseError(w *watchReader, start int64, emitted bool, err error) error {
	if w.err != nil {
		return fmt.Errorf("ocr: read the file: %w", w.err)
	}
	if start > 0 && !emitted {
		return fmt.Errorf("%w: %v", errNotACluster, err)
	}
	return err
}

// readTrackRange reads the track's display sets from byte start (0: the file's start, else a
// cluster) up to byte stop (-1: the end).
func readTrackRange(ctx context.Context, rs io.ReadSeeker, track uint8, start, stop, size int64, events *int, emit func(ImageEvent) error) error {
	if _, err := rs.Seek(start, io.SeekStart); err != nil {
		return err
	}
	r := &watchReader{r: rs, pos: start, furthest: start}
	emitted := false
	packets := 0
	demuxer, err := matroska.NewDemuxer(r, matroska.IDSegmentInfo)
	if err != nil {
		return parseError(r, start, false, fmt.Errorf("ocr: open the file: %w", err))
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
			if start > 0 && packets == 0 {
				// Not one block of any track from here to the end: what matched wasn't a cluster
				// (a real one holds the video's blocks).
				if r.err != nil {
					return fmt.Errorf("ocr: read the file: %w", r.err)
				}
				return errNotACluster
			}
			if r.err != nil {
				return fmt.Errorf("ocr: read the file: %w", r.err)
			}
			if size > 0 && r.furthest < size-endSlack(size) {
				return fmt.Errorf("%w (at byte %d of %d)", ErrReadEndedEarly, r.furthest, size)
			}
			return flush(0)
		}
		if err != nil {
			if cerr := ctx.Err(); cerr != nil {
				return cerr
			}
			return parseError(r, start, emitted, fmt.Errorf("ocr: read the track: %w", err))
		}
		packets++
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
		emitted = true
	}
}

// clusterID is the Matroska Cluster element's ID.
const clusterID = "\x1F\x43\xB6\x75"

// looksLikeCluster checks what follows a Cluster ID: a valid element size, then the cluster's
// Timestamp element (ID 0xE7, which muxers write first). Bytes not seen yet (at the end of a
// read) pass; the demuxer has the last word.
func looksLikeCluster(after []byte) bool {
	if len(after) == 0 {
		return true
	}
	first := after[0]
	if first == 0 {
		return false // no size can start with 0x00
	}
	n := 1
	for first&0x80 == 0 {
		first <<= 1
		n++
	}
	if len(after) <= n {
		return true
	}
	return after[n] == 0xE7
}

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
			if data[i] == clusterID[0] && data[i+1] == clusterID[1] && data[i+2] == clusterID[2] && data[i+3] == clusterID[3] &&
				looksLikeCluster(data[i+len(clusterID):]) {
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
