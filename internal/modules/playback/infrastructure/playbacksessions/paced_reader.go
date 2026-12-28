package playbacksessions

import (
	"io"
	"sort"
	"sync"
	"time"

	matroska "seanime/internal/modules/playback/contracts/matroska"
)

// The side channel reads the file from each seek to its end for the subtitles. Unpaced, it read
// the whole episode through the loopback source in a few minutes (test-server run: the source's
// cache reached its 512 MiB cap within a minute of a paced 480p conversion), downloading far
// ahead of the paced converter.
//
// It is paced by media time (fifth review of #376): the reader may be at most sideAheadSeconds of
// video ahead of where the player can be, taken as the media time where the reading started plus
// twice the wall time since (a player at up to 2x speed). The media time of a byte position comes from the file's Cues (the cluster each
// cue points at), so a stretch above the average bitrate (an opening with big karaoke subtitles)
// is read as fast as it plays, which a pace in bytes didn't do. Without Cues it falls back to a
// pace in bytes, generous enough for a variable bitrate: the first sideBurstSeconds of the file at
// once, then sideReadRate times the average bitrate.
const (
	sideAheadSeconds = 60
	// sideMediaRate is how fast the allowed media time grows: twice the wall clock, so the
	// subtitles keep up with a player at up to 2x speed (the server doesn't know the speed).
	sideMediaRate = 2.0
	sideReadRate     = 3
	sideBurstSeconds = 120
	// sideMinRate keeps a tiny file (or a wrong duration) from crawling.
	sideMinRate = 256 << 10
	// sideMaxRead bounds one read, so a gate is checked often.
	sideMaxRead = 256 << 10
)

// cueClock maps a byte position to the media time of the cluster it is in (the latest cue at or
// before it).
type cueClock struct {
	pos []int64
	sec []float64
}

func newCueClock(cues []*matroska.CueInfo) *cueClock {
	type pt struct {
		pos int64
		sec float64
	}
	pts := make([]pt, 0, len(cues))
	for _, c := range cues {
		if c != nil {
			pts = append(pts, pt{int64(c.Position), float64(c.Time) / 1e9})
		}
	}
	if len(pts) == 0 {
		return nil
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i].pos < pts[j].pos })
	c := &cueClock{}
	for _, p := range pts {
		c.pos = append(c.pos, p.pos)
		c.sec = append(c.sec, p.sec)
	}
	return c
}

// at returns the media time at byte pos (false before the first cue).
func (c *cueClock) at(pos int64) (float64, bool) {
	i := sort.Search(len(c.pos), func(i int) bool { return c.pos[i] > pos }) - 1
	if i < 0 {
		return 0, false
	}
	return c.sec[i], true
}

// sideReader is the side channel's reader, paced by media time (clock set) or by bytes. Close
// wakes a Read waiting for its turn.
type sideReader struct {
	r     io.ReadSeekCloser
	now   func() time.Time
	sleep func(d time.Duration, done <-chan struct{}) bool

	// media time pacing
	clock      *cueClock
	pos        int64
	started    bool
	startMedia float64
	startWall  time.Time

	// byte pacing (no Cues)
	rate  float64
	burst int64
	read  int64

	closeOnce sync.Once
	done      chan struct{}
}

// pacedOpen wraps open's readers with the side channel's pace for a file of size bytes lasting
// seconds with these cues; without cues, size or duration, by bytes or not at all.
func pacedOpen(open func() (io.ReadSeekCloser, error), cues []*matroska.CueInfo, size int64, seconds float64) func() (io.ReadSeekCloser, error) {
	clock := newCueClock(cues)
	if clock == nil && (size <= 0 || seconds <= 0) {
		return open
	}
	return func() (io.ReadSeekCloser, error) {
		r, err := open()
		if err != nil {
			return nil, err
		}
		return newSideReader(r, clock, size, seconds, time.Now, sleepUnlessDone), nil
	}
}

func newSideReader(r io.ReadSeekCloser, clock *cueClock, size int64, seconds float64, now func() time.Time, sleep func(time.Duration, <-chan struct{}) bool) *sideReader {
	s := &sideReader{r: r, clock: clock, now: now, sleep: sleep, done: make(chan struct{})}
	if clock == nil && size > 0 && seconds > 0 {
		bps := float64(size) / seconds
		s.rate = max(bps*sideReadRate, sideMinRate)
		s.burst = int64(bps * sideBurstSeconds)
	}
	return s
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

// wait returns how long the next read waits (0: none).
func (s *sideReader) wait() time.Duration {
	now := s.now()
	if s.clock != nil {
		media, ok := s.clock.at(s.pos)
		if !s.started {
			s.started, s.startMedia, s.startWall = true, media, now
		}
		if !ok {
			return 0
		}
		allowed := s.startMedia + sideMediaRate*now.Sub(s.startWall).Seconds() + sideAheadSeconds
		if media > allowed {
			return time.Duration((media - allowed) / sideMediaRate * float64(time.Second))
		}
		return 0
	}
	if s.rate <= 0 {
		return 0
	}
	if !s.started {
		s.started, s.startWall = true, now
	}
	over := s.read - s.burst
	if over <= 0 {
		return 0
	}
	due := time.Duration(float64(over) / s.rate * float64(time.Second))
	return due - now.Sub(s.startWall)
}

func (s *sideReader) Read(b []byte) (int, error) {
	if w := s.wait(); w > 0 && !s.sleep(w, s.done) {
		return 0, io.ErrClosedPipe
	}
	if len(b) > sideMaxRead {
		b = b[:sideMaxRead]
	}
	n, err := s.r.Read(b)
	s.read += int64(n)
	s.pos += int64(n)
	return n, err
}

func (s *sideReader) Seek(offset int64, whence int) (int64, error) {
	n, err := s.r.Seek(offset, whence)
	if err == nil {
		s.pos = n
	}
	return n, err
}

func (s *sideReader) Close() error {
	s.closeOnce.Do(func() { close(s.done) })
	return s.r.Close()
}
