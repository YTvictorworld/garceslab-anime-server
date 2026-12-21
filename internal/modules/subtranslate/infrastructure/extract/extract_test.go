package extract

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"seanime/internal/modules/subtranslate/domain"
)

func TestHeader(t *testing.T) {
	e := newEnv(t, mkvOpts{}, Options{})
	h := e.header(t)

	reqs, _ := e.srv.stats()
	assert.Equal(t, 1, reqs, "everything is in the first 2 MiB")
	require.Len(t, h.Tracks, 2, "only subtitle tracks")

	a := h.Tracks[0]
	assert.Equal(t, uint64(tASS), a.Number)
	assert.Equal(t, uint64(0xA55A55), a.UID)
	assert.Equal(t, "S_TEXT/ASS", a.CodecID)
	assert.Equal(t, assHeader, string(a.CodecPrivate), "codec private without the trailing NUL")
	assert.Equal(t, "spa", a.Language)
	assert.Equal(t, "es-419", a.LanguageIETF)
	assert.Equal(t, "Full, Signs", a.Name)
	assert.True(t, a.Default, "FlagDefault defaults to 1")
	assert.False(t, a.Forced)

	s := h.Tracks[1]
	assert.Equal(t, uint64(tSRT), s.Number)
	assert.Equal(t, uint64(0x5E7), s.UID)
	assert.Equal(t, "S_TEXT/UTF8", s.CodecID)
	assert.Equal(t, "eng", s.Language, "language defaults to eng")
	assert.Empty(t, s.CodecPrivate)
	assert.False(t, s.Default)
	assert.True(t, s.Forced)

	assert.Equal(t, 48*5*time.Second, h.Duration)
	assert.Equal(t, []Chapter{
		{Start: 0, End: 90 * time.Second, Title: "Opening"},
		{Start: 90 * time.Second, End: 240 * time.Second, Title: "Part A"},
	}, h.Chapters, "hidden chapters are left out; a missing end is the next start or the duration")
	assert.Greater(t, h.cuesPos, int64(0))
	assert.Greater(t, h.firstCluster, int64(0))
}

func TestHeaderFollowsSeekHeadBeyondFirstRead(t *testing.T) {
	e := newEnv(t, mkvOpts{padBeforeChapters: 3 << 20}, Options{})
	h := e.header(t)
	reqs, _ := e.srv.stats()
	assert.Equal(t, 2, reqs, "the first 2 MiB, then the Chapters element")
	require.Len(t, h.Chapters, 2)
	assert.Equal(t, "Opening", h.Chapters[0].Title)
	assert.Equal(t, int64(-1), h.firstCluster, "the clusters are past the first read")
	assert.Greater(t, h.walkFrom, int64(0))
}

func TestExtractASS(t *testing.T) {
	e := newEnv(t, mkvOpts{}, Options{})
	h := e.header(t)
	batches, err := e.collect(t, h, tASS, -1)
	require.NoError(t, err)
	got := flatten(batches)
	require.Equal(t, e.file.ass, got)
	assert.Equal(t, "Hola, mundo 0, {\\i1}qué tal{\\i0}", got[0].Text, "commas in the text are kept")
	assert.Equal(t, "Ana", got[0].Name)
	assert.Equal(t, 10, got[0].MarginV)
	assert.Equal(t, 1, got[1].Layer)
	assert.Equal(t, "Sign", got[1].Style)
	assert.Equal(t, 6*time.Second, got[2].Start)
	assert.Equal(t, 8*time.Second, got[2].End)
	assert.Greater(t, len(batches), 1, "lines come in batches while reading")
}

func TestExtractSRT(t *testing.T) {
	e := newEnv(t, mkvOpts{}, Options{})
	h := e.header(t)
	batches, err := e.collect(t, h, tSRT, -1)
	require.NoError(t, err)
	assert.Equal(t, e.file.srt, flatten(batches))
}

func TestExtractFocusFirst(t *testing.T) {
	e := newEnv(t, mkvOpts{}, Options{})
	h := e.header(t)
	focus := 150 * time.Second
	batches, err := e.collect(t, h, tASS, focus)
	require.NoError(t, err)

	inWindow := func(l domain.Line) bool {
		return l.Start >= focus-30*time.Second && l.Start <= focus+5*time.Minute
	}
	require.NotEmpty(t, batches)
	for _, l := range batches[0] {
		assert.True(t, inWindow(l), "first batch is around the focus: %v", l.Start)
	}
	got := flatten(batches)
	lastIn, firstOut := -1, len(got)
	for i, l := range got {
		if inWindow(l) {
			lastIn = i
		} else if i < firstOut {
			firstOut = i
		}
	}
	assert.Less(t, lastIn, firstOut, "the whole window comes before the rest")
	for _, b := range batches {
		assert.True(t, sort.SliceIsSorted(b, func(i, j int) bool { return b[i].Start < b[j].Start }), "each batch is in time order")
	}
	sort.SliceStable(got, func(i, j int) bool { return got[i].Start < got[j].Start })
	assert.Equal(t, e.file.ass, got, "every event exactly once")
}

func TestExtractReadsLittleAndMergesRanges(t *testing.T) {
	e := newEnv(t, mkvOpts{}, Options{})
	h := e.header(t)
	e.srv.reset()
	_, err := e.collect(t, h, tASS, -1)
	require.NoError(t, err)
	reqs, read := e.srv.stats()
	clusters := 48
	// One read for the Cues, then about one per cluster (the cluster header and its
	// subtitle blocks merge; blocks at the end of a cluster merge with the next header).
	assert.LessOrEqual(t, reqs, clusters+3, "requests")
	assert.Less(t, reqs, len(e.file.ass), "fewer requests than cues")
	assert.Less(t, read, int64(len(e.file.data))/20, "bytes read (%d of %d)", read, len(e.file.data))
	t.Logf("requests=%d read=%d size=%d", reqs, read, len(e.file.data))
}

func TestExtractPacing(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 8}, Options{MinInterval: 1500 * time.Millisecond})
	h := e.header(t)
	e.srv.reset()
	_, err := e.collect(t, h, tASS, -1)
	require.NoError(t, err)
	starts := e.srv.startTimes()
	require.Greater(t, len(starts), 3)
	for i := 1; i < len(starts); i++ {
		assert.GreaterOrEqual(t, starts[i].Sub(starts[i-1]), 1500*time.Millisecond, "request %d", i)
	}
}

func TestExtractRetryAfterSeconds(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 8}, Options{})
	h := e.header(t)
	e.srv.setHook(func(n int, w http.ResponseWriter, r *http.Request) bool {
		if n == 3 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			return true
		}
		return false
	})
	batches, err := e.collect(t, h, tASS, -1)
	require.NoError(t, err)
	assert.Equal(t, e.file.ass, flatten(batches))
	assert.Contains(t, e.clock.Sleeps(), 7*time.Second)
	for _, d := range e.clock.Sleeps() {
		assert.LessOrEqual(t, d, 7*time.Second, "no other long wait")
	}
}

func TestExtractRetryAfterDate(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 4}, Options{})
	h := e.header(t)
	e.srv.setHook(func(n int, w http.ResponseWriter, r *http.Request) bool {
		if n == 2 {
			w.Header().Set("Retry-After", e.clock.Now().Add(12*time.Second).Format(http.TimeFormat))
			w.WriteHeader(http.StatusServiceUnavailable)
			return true
		}
		return false
	})
	_, err := e.collect(t, h, tASS, -1)
	require.NoError(t, err)
	assert.Contains(t, e.clock.Sleeps(), 12*time.Second)
}

func TestExtractBackoffDoublesUpToCap(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 4}, Options{MaxBackoff: 30 * time.Second})
	h := e.header(t)
	e.srv.setHook(func(n int, w http.ResponseWriter, r *http.Request) bool {
		if n >= 1 && n <= 4 {
			w.WriteHeader(http.StatusTooManyRequests)
			return true
		}
		return false
	})
	batches, err := e.collect(t, h, tASS, -1)
	require.NoError(t, err)
	assert.Equal(t, e.file.ass, flatten(batches))
	var long []time.Duration
	for _, d := range e.clock.Sleeps() {
		if d > time.Second {
			long = append(long, d)
		}
	}
	assert.Equal(t, []time.Duration{10 * time.Second, 20 * time.Second, 30 * time.Second, 30 * time.Second}, long)
}

func TestExtractNetworkErrorBacksOff(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 4}, Options{})
	h := e.header(t)
	e.srv.setHook(func(n int, w http.ResponseWriter, r *http.Request) bool {
		if n == 1 {
			// The answer starts and the connection drops in the middle of the body.
			var start int64
			_, _ = fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &start)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, start+99, len(e.file.data)))
			w.Header().Set("Content-Length", "100")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(make([]byte, 10))
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		return false
	})
	batches, err := e.collect(t, h, tASS, -1)
	require.NoError(t, err)
	assert.Equal(t, e.file.ass, flatten(batches))
	assert.Contains(t, e.clock.Sleeps(), 10*time.Second)
}

func TestExtractForbiddenOpensFreshLink(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 4}, Options{})
	h := e.header(t) // link 1, released after Header
	e.srv.setHook(func(n int, w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Query().Get("token") == "2" {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		return false
	})
	batches, err := e.collect(t, h, tASS, -1)
	require.NoError(t, err)
	assert.Equal(t, e.file.ass, flatten(batches))
	opened, released := e.links.counts()
	assert.Equal(t, 3, opened, "header link, rejected link, fresh link")
	assert.Equal(t, []int{1, 2, 3}, released, "every link is released, the rejected one first")
}

func TestExtractForbiddenGivesUp(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 4}, Options{})
	h := e.header(t)
	e.srv.setHook(func(n int, w http.ResponseWriter, r *http.Request) bool {
		w.WriteHeader(http.StatusGone)
		return true
	})
	_, err := e.collect(t, h, tASS, -1)
	require.ErrorIs(t, err, ErrLinkRejected)
	opened, released := e.links.counts()
	assert.Equal(t, 1+1+maxLinkRefreshes, opened)
	assert.Len(t, released, opened)
	assert.NotContains(t, err.Error(), "token", "no URL in errors")
	assert.NotContains(t, err.Error(), "127.0.0.1")
}

func TestExtractNoCues(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 4, noSubCues: true}, Options{})
	h := e.header(t)
	_, err := e.collect(t, h, tASS, -1)
	require.ErrorIs(t, err, ErrNoCues)
}

func TestExtractScanFallback(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    mkvOpts
	}{
		{"known cluster sizes", mkvOpts{clusters: 12, noSubCues: true}},
		{"unknown cluster sizes", mkvOpts{clusters: 12, noSubCues: true, unknownClusterSize: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const rate = 1 << 20
			e := newEnv(t, tc.o, Options{AllowScan: true, ScanBytesPerSec: rate, MaxRead: 1 << 20, MinInterval: 100 * time.Millisecond})
			h := e.header(t)
			e.srv.reset()
			start := e.clock.Now()
			batches, err := e.collect(t, h, tASS, -1)
			require.NoError(t, err)
			assert.Equal(t, e.file.ass, flatten(batches))

			srt, err := e.collect(t, h, tSRT, -1)
			require.NoError(t, err)
			assert.Equal(t, e.file.srt, flatten(srt), "scan numbers SRT lines in file order")

			_, read := e.srv.stats()
			elapsed := e.clock.Now().Sub(start)
			// Two scans; each may read its last chunk without waiting for it.
			minElapsed := time.Duration(float64(read-2*(1<<20)) / rate * float64(time.Second))
			assert.GreaterOrEqual(t, elapsed, minElapsed, "bandwidth cap (read %d bytes)", read)
			var long int
			for _, d := range e.clock.Sleeps() {
				if d > 100*time.Millisecond {
					long++
				}
			}
			assert.Greater(t, long, 0, "the scan waits for its bandwidth")
		})
	}
}

func TestExtractScanFindsClustersPastTheFirstRead(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    mkvOpts
	}{
		{"first cluster from the video cues", mkvOpts{clusters: 6, videoFrame: 64 << 10, noSubCues: true, padBeforeChapters: 3 << 20}},
		{"first cluster by walking the top level", mkvOpts{clusters: 6, videoFrame: 64 << 10, noCues: true, padBeforeChapters: 3 << 20}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, tc.o, Options{AllowScan: true})
			h := e.header(t)
			require.Equal(t, int64(-1), h.firstCluster)
			e.srv.reset()
			batches, err := e.collect(t, h, tASS, -1)
			require.NoError(t, err)
			assert.Equal(t, e.file.ass, flatten(batches))
			_, read := e.srv.stats()
			assert.Less(t, read, int64(len(e.file.data))/2, "the padding is not downloaded")
		})
	}
}

func TestExtractCuesWithoutRelativePosition(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 6, noRelPos: true, videoFrame: 64 << 10}, Options{})
	h := e.header(t)
	batches, err := e.collect(t, h, tASS, -1)
	require.NoError(t, err)
	assert.Equal(t, e.file.ass, flatten(batches))

	srt, err := e.collect(t, h, tSRT, 10*time.Second)
	require.NoError(t, err)
	got := flatten(srt)
	sort.SliceStable(got, func(i, j int) bool { return got[i].Start < got[j].Start })
	assert.Equal(t, e.file.srt, got, "ReadOrder from the cues even when whole clusters are read")
}

func TestExtractCancelStopsPromptly(t *testing.T) {
	e := newEnv(t, mkvOpts{}, Options{})
	h := e.header(t)
	e.srv.reset()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var atCancel int
	err := e.x.Extract(ctx, e.links.link, h, tASS, -1, func(b []domain.Line) error {
		atCancel, _ = e.srv.stats()
		cancel()
		return nil
	})
	require.ErrorIs(t, err, context.Canceled)
	reqs, _ := e.srv.stats()
	assert.Equal(t, atCancel, reqs, "no request after the cancel")
	opened, released := e.links.counts()
	assert.Len(t, released, opened, "links released")
}

func TestExtractCancelDuringBackoff(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 4}, Options{})
	h := e.header(t)
	e.srv.setHook(func(n int, w http.ResponseWriter, r *http.Request) bool {
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.clock.onSleep = func(n int) {
		if n == 5 {
			cancel()
		}
	}
	err := e.x.Extract(ctx, e.links.link, h, tASS, -1, func([]domain.Line) error { return nil })
	require.ErrorIs(t, err, context.Canceled)
}

func TestEmitErrorStops(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 8}, Options{})
	h := e.header(t)
	boom := errors.New("boom")
	calls := 0
	err := e.x.Extract(context.Background(), e.links.link, h, tASS, -1, func([]domain.Line) error {
		calls++
		return boom
	})
	require.ErrorIs(t, err, boom)
	assert.Equal(t, 1, calls)
}

func TestServerWithoutRange(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 4}, Options{})
	e.srv.set(func(s *fileServer) { s.noRange = true })
	_, err := e.x.Header(context.Background(), e.links.link)
	require.ErrorIs(t, err, ErrNoRange)
}

func TestHeaderStrippingCompression(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 6, srtStrip: []byte("- ")}, Options{})
	h := e.header(t)
	batches, err := e.collect(t, h, tSRT, -1)
	require.NoError(t, err)
	got := flatten(batches)
	assert.Equal(t, e.file.srt, got)
	assert.True(t, strings.HasPrefix(got[0].Text, "- Línea"))
}

func TestZlibCompression(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 6, assZlib: true}, Options{})
	h := e.header(t)
	batches, err := e.collect(t, h, tASS, -1)
	require.NoError(t, err)
	assert.Equal(t, e.file.ass, flatten(batches))
}

func TestExtractUnknownTrack(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 2}, Options{})
	h := e.header(t)
	_, err := e.collect(t, h, tVideo, -1)
	require.ErrorIs(t, err, ErrTrackNotFound, "the video track is not a subtitle track")
}

func TestNotMatroska(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 2}, Options{})
	e.srv.set(func(s *fileServer) { s.data = []byte("<html>not a video</html>") })
	_, err := e.x.Header(context.Background(), e.links.link)
	require.ErrorIs(t, err, ErrNotMatroska)
}
