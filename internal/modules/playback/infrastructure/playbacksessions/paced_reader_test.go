package playbacksessions

import (
	"bytes"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type nopCloser struct{ *bytes.Reader }

func (nopCloser) Close() error { return nil }

// Fourth review of #376: the side channel read the whole file unpaced, and the loopback source's
// cache filled to its cap within a minute of a paced conversion. It reads the first burst at
// once, then at the pace; Close wakes a waiting read.
func TestSideChannelReaderIsPaced(t *testing.T) {
	now := time.Unix(0, 0)
	var slept []time.Duration
	sleep := func(d time.Duration, _ <-chan struct{}) bool { slept = append(slept, d); now = now.Add(d); return true }
	data := make([]byte, 10_000)
	r := newPacedReader(nopCloser{bytes.NewReader(data)}, 1000, 4000, func() time.Time { return now }, sleep)
	buf := make([]byte, 250)
	for read := 0; read < 4000; {
		n, err := r.Read(buf)
		require.NoError(t, err)
		read += n
	}
	require.Empty(t, slept, "the burst is read at once")
	_, err := r.Read(buf) // the burst is over: on time (0 s past it)
	require.NoError(t, err)
	_, err = r.Read(buf) // 250 bytes past the burst at 1000 B/s: a quarter of a second
	require.NoError(t, err)
	require.Equal(t, []time.Duration{250 * time.Millisecond}, slept)

	// The whole file takes about (10000-4000)/1000 = 6 s, not an instant.
	_, err = io.Copy(io.Discard, r)
	require.NoError(t, err)
	require.InDelta(t, 6.0, now.Sub(time.Unix(0, 0)).Seconds(), 0.3)

	// Close wakes a read waiting for its turn.
	w := newPacedReader(nopCloser{bytes.NewReader(data)}, 1, 0, time.Now, sleepUnlessDone)
	_, _ = w.Read(make([]byte, 1))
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

func TestPacedOpenFromTheFile(t *testing.T) {
	open := func() (io.ReadSeekCloser, error) { return nopCloser{bytes.NewReader(nil)}, nil }
	r, err := pacedOpen(open, 1_440_000_000, 1440)()
	require.NoError(t, err)
	p, ok := r.(*pacedReader)
	require.True(t, ok)
	require.InDelta(t, 1.5e6, p.rate, 1, "1.5 times the file's 1 MB/s")
	require.Equal(t, int64(60e6), p.burst, "a minute of the file at once")
	r, err = pacedOpen(open, 0, 1440)()
	require.NoError(t, err)
	_, ok = r.(*pacedReader)
	require.False(t, ok, "without a size: as it is")
}
