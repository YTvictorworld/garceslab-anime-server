package playbacksessions

import (
	"io"
	"sync"
	"time"
)

// The side channel reads the file from each seek to its end for the subtitles. Unpaced, it read
// the whole episode through the loopback source in a few minutes (test-server run: the source's
// cache reached its 512 MiB cap within a minute of a paced 480p conversion), downloading far
// ahead of the paced converter. It now reads like the converter (cassette/pacing.go): the first
// sideBurstSeconds of the file at once, then at sideReadRate times the file's average bitrate,
// so the subtitles stay ahead of the player and the download stays near it.
const (
	sideReadRate     = 1.5
	sideBurstSeconds = 60
	// sideMinRate keeps a tiny file (or a wrong duration) from crawling.
	sideMinRate = 256 << 10
)

// pacedReader reads at most rate bytes a second after the first burst bytes; Seek is free. Close
// wakes a Read waiting for its turn.
type pacedReader struct {
	r     io.ReadSeekCloser
	rate  float64
	burst int64
	now   func() time.Time
	sleep func(d time.Duration, done <-chan struct{}) bool

	start time.Time
	read  int64

	closeOnce sync.Once
	done      chan struct{}
}

// pacedOpen wraps open's readers with the side channel's pace for a file of size bytes lasting
// seconds; without a size or a duration the reader is returned as it is.
func pacedOpen(open func() (io.ReadSeekCloser, error), size int64, seconds float64) func() (io.ReadSeekCloser, error) {
	if size <= 0 || seconds <= 0 {
		return open
	}
	bps := float64(size) / seconds
	rate := max(bps*sideReadRate, sideMinRate)
	burst := int64(bps * sideBurstSeconds)
	return func() (io.ReadSeekCloser, error) {
		r, err := open()
		if err != nil {
			return nil, err
		}
		return newPacedReader(r, rate, burst, time.Now, sleepUnlessDone), nil
	}
}

func newPacedReader(r io.ReadSeekCloser, rate float64, burst int64, now func() time.Time, sleep func(time.Duration, <-chan struct{}) bool) *pacedReader {
	return &pacedReader{r: r, rate: rate, burst: burst, now: now, sleep: sleep, start: now(), done: make(chan struct{})}
}

func sleepUnlessDone(d time.Duration, done <-chan struct{}) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-done:
		return false
	}
}

func (p *pacedReader) Read(b []byte) (int, error) {
	if over := p.read - p.burst; over > 0 {
		due := time.Duration(float64(over) / p.rate * float64(time.Second))
		if wait := due - p.now().Sub(p.start); wait > 0 && !p.sleep(wait, p.done) {
			return 0, io.ErrClosedPipe
		}
	}
	if limit := int(p.rate / 4); limit > 0 && len(b) > limit {
		b = b[:limit] // a quarter of a second at a time: no long bursts past the pace
	}
	n, err := p.r.Read(b)
	p.read += int64(n)
	return n, err
}

func (p *pacedReader) Seek(offset int64, whence int) (int64, error) { return p.r.Seek(offset, whence) }

func (p *pacedReader) Close() error {
	p.closeOnce.Do(func() { close(p.done) })
	return p.r.Close()
}
