package playbacksessions

import (
	"bytes"
	"io"
	"testing"
	"time"

	matroska "seanime/internal/modules/playback/contracts/matroska"

	"github.com/stretchr/testify/require"
)

type nopCloser struct{ *bytes.Reader }

func (nopCloser) Close() error { return nil }

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }
func (c *fakeClock) sleep(d time.Duration, _ <-chan struct{}) bool {
	c.t = c.t.Add(d)
	return true
}

// A file of 300 s with a cue every 2 s: 30 KB a second, but the first 60 s (an opening with big
// karaoke subtitles) at 75 KB a second, 2.5 times the rest.
func variableBitrateFile() ([]byte, []*matroska.CueInfo) {
	var cues []*matroska.CueInfo
	pos := 0
	for sec := 0; sec < 300; sec += 2 {
		cues = append(cues, &matroska.CueInfo{Time: uint64(sec) * 1e9, Position: uint64(pos)})
		per := 30_000
		if sec < 60 {
			per = 75_000
		}
		pos += 2 * per
	}
	return make([]byte, pos), cues
}

// Fifth review of #376: the side channel's reader paced in bytes (1.5 times the average bitrate),
// so in a stretch above the average (an opening at 2.5 times) it fell behind playback and the
// subtitles came late. It is paced by media time now: the first minute at once, then as fast as
// the video plays, whatever the bytes.
func TestSideChannelReaderIsPacedByMediaTime(t *testing.T) {
	data, cues := variableBitrateFile()
	clk := &fakeClock{t: time.Unix(0, 0)}
	r := newSideReader(nopCloser{bytes.NewReader(data)}, newCueClock(cues), int64(len(data)), 300, clk.now, clk.sleep)
	clock := newCueClock(cues)
	buf := make([]byte, 32*1024)
	pos := int64(0)
	maxLead := 0.0
	for {
		n, err := r.Read(buf)
		pos += int64(n)
		if media, ok := clock.at(pos); ok {
			lead := media - 2*clk.t.Sub(time.Unix(0, 0)).Seconds()
			maxLead = max(maxLead, lead)
		}
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
	}
	// The high-bitrate opening (2.5x) is read within the first minute, at once.
	elapsed := clk.t.Sub(time.Unix(0, 0)).Seconds()
	require.InDelta(t, (300-60-2)/2.0, elapsed, 3, "the whole 300 s file takes about 120 s: a minute ahead, then twice playing speed")
	require.LessOrEqual(t, maxLead, 60.0+2+0.5, "never more than a minute (and a cue) ahead of a 2x player")
}

// The opening at 2.5 times the average bitrate is read within the first wall seconds: the
// subtitles of the high-bitrate stretch come at once (a byte pace of 1.5 times the average with a
// 60 s burst covered only about 24 s of it).
func TestSideChannelReaderReadsAHighBitrateOpeningAtOnce(t *testing.T) {
	data, cues := variableBitrateFile()
	clk := &fakeClock{t: time.Unix(0, 0)}
	r := newSideReader(nopCloser{bytes.NewReader(data)}, newCueClock(cues), int64(len(data)), 300, clk.now, clk.sleep)
	opening := int64(60 * 75_000)
	got, err := io.CopyN(io.Discard, r, opening)
	require.NoError(t, err)
	require.Equal(t, opening, got)
	require.Zero(t, clk.t.Sub(time.Unix(0, 0)), "no wait for the first minute, however big")
}

// After a seek the pace starts again from where the reading starts.
func TestSideChannelReaderAfterASeek(t *testing.T) {
	data, cues := variableBitrateFile()
	clk := &fakeClock{t: time.Unix(1000, 0)}
	r := newSideReader(nopCloser{bytes.NewReader(data)}, newCueClock(cues), int64(len(data)), 300, clk.now, clk.sleep)
	clock := newCueClock(cues)
	// Seek to the cue at 150 s.
	var at int64
	for _, c := range cues {
		if c.Time == 150e9 {
			at = int64(c.Position)
		}
	}
	_, err := r.Seek(at, io.SeekStart)
	require.NoError(t, err)
	// Up to 210 s at once.
	upTo := int64(0)
	for _, c := range cues {
		if c.Time == 210e9 {
			upTo = int64(c.Position)
		}
	}
	_, err = io.CopyN(io.Discard, r, upTo-at)
	require.NoError(t, err)
	require.Zero(t, clk.t.Sub(time.Unix(1000, 0)))
	media, _ := clock.at(upTo + 1)
	require.Equal(t, 210.0, media)
}

// Close wakes a read waiting for its turn.
func TestSideChannelReaderCloseWakesARead(t *testing.T) {
	data, cues := variableBitrateFile()
	w := newSideReader(nopCloser{bytes.NewReader(data)}, newCueClock(cues), int64(len(data)), 300, time.Now, sleepUnlessDone)
	_, err := w.Seek(int64(cues[100].Position), io.SeekStart) // 200 s
	require.NoError(t, err)
	_, _ = w.Read(make([]byte, 1)) // starts the clock at 200 s
	_, err = w.Seek(int64(cues[140].Position), io.SeekStart) // 280 s: 80 s ahead
	require.NoError(t, err)
	errs := make(chan error, 1)
	go func() { _, err := w.Read(make([]byte, 1)); errs <- err }()
	time.Sleep(20 * time.Millisecond)
	require.NoError(t, w.Close())
	select {
	case err := <-errs:
		require.ErrorIs(t, err, io.ErrClosedPipe)
	case <-time.After(2 * time.Second):
		t.Fatal("Close didn't wake the read")
	}
}

// Without Cues: by bytes, 3 times the average bitrate after a 120 s burst.
func TestSideChannelReaderWithoutCues(t *testing.T) {
	open := func() (io.ReadSeekCloser, error) { return nopCloser{bytes.NewReader(nil)}, nil }
	r, err := pacedOpen(open, nil, 1_440_000_000, 1440)()
	require.NoError(t, err)
	s, ok := r.(*sideReader)
	require.True(t, ok)
	require.Nil(t, s.clock)
	require.InDelta(t, 3e6, s.rate, 1, "3 times the file's 1 MB/s")
	require.Equal(t, int64(120e6), s.burst, "two minutes of the file at once")
	r, err = pacedOpen(open, nil, 0, 1440)()
	require.NoError(t, err)
	_, ok = r.(*sideReader)
	require.False(t, ok, "without Cues, size or duration: as it is")
}
