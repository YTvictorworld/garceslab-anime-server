package extract

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"seanime/internal/modules/subtranslate/domain"
)

// fakeClock advances instantly on Sleep and records the sleeps.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	sleeps  []time.Duration
	onSleep func(n int) // called after the n-th sleep (1-based), outside the lock
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.sleeps = append(c.sleeps, d)
	n := len(c.sleeps)
	hook := c.onSleep
	c.mu.Unlock()
	if hook != nil {
		hook(n)
	}
	return ctx.Err()
}

func (c *fakeClock) Sleeps() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Duration(nil), c.sleeps...)
}

// fileServer serves bytes with Range support, counts requests and lets a test inject answers.
type fileServer struct {
	data  []byte
	clock *fakeClock

	mu       sync.Mutex
	requests int
	bytes    int64
	starts   []time.Time
	tokens   []string
	noRange  bool
	// hook may answer a request itself (n is 0-based); return true when it did.
	hook func(n int, w http.ResponseWriter, r *http.Request) bool
}

func (s *fileServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	n := s.requests
	s.requests++
	s.starts = append(s.starts, s.clock.Now())
	s.tokens = append(s.tokens, r.URL.Query().Get("token"))
	hook, noRange, data := s.hook, s.noRange, s.data
	s.mu.Unlock()
	if hook != nil && hook(n, w, r) {
		return
	}
	if noRange {
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}
	spec, ok := strings.CutPrefix(r.Header.Get("Range"), "bytes=")
	a, b, ok2 := strings.Cut(spec, "-")
	if !ok || !ok2 {
		http.Error(w, "range required", http.StatusBadRequest)
		return
	}
	start, err1 := strconv.ParseInt(a, 10, 64)
	end, err2 := strconv.ParseInt(b, 10, 64)
	size := int64(len(data))
	if err1 != nil || err2 != nil || start >= size {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	if end >= size {
		end = size - 1
	}
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	// Counted before the body is written: the client can read it and go on before Write
	// returns here, so counting after it raced with stats() and reset() (a late count of the
	// header's last read landed after the reset and made the scan look too fast).
	s.mu.Lock()
	s.bytes += end - start + 1
	s.mu.Unlock()
	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write(data[start : end+1])
}

func (s *fileServer) stats() (int, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests, s.bytes
}

func (s *fileServer) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests, s.bytes, s.starts, s.tokens = 0, 0, nil, nil
}

func (s *fileServer) startTimes() []time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Time(nil), s.starts...)
}

func (s *fileServer) set(f func(s *fileServer)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(s)
}

func (s *fileServer) setHook(h func(n int, w http.ResponseWriter, r *http.Request) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hook = h
}

// links hands out "fresh" links (token=1, 2, …) and counts releases.
type links struct {
	base     string
	mu       sync.Mutex
	opened   int
	released []int
}

func (l *links) link(ctx context.Context) (string, func(), error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.opened++
	n := l.opened
	return fmt.Sprintf("%s/file.mkv?token=%d", l.base, n), func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.released = append(l.released, n)
	}, nil
}

func (l *links) counts() (int, []int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.opened, append([]int(nil), l.released...)
}

type env struct {
	file  mkvFile
	srv   *fileServer
	http  *httptest.Server
	clock *fakeClock
	links *links
	x     *Extractor
}

func newEnv(t *testing.T, o mkvOpts, opts Options) *env {
	t.Helper()
	e := &env{file: buildMKV(o), clock: newFakeClock()}
	e.srv = &fileServer{data: e.file.data, clock: e.clock}
	e.http = httptest.NewServer(e.srv)
	t.Cleanup(e.http.Close)
	e.links = &links{base: e.http.URL}
	if opts.Clock == nil {
		opts.Clock = e.clock
	}
	opts.HTTPClient = e.http.Client()
	e.x = New(opts)
	return e
}

func (e *env) header(t *testing.T) *Header {
	t.Helper()
	h, err := e.x.Header(context.Background(), e.links.link)
	if err != nil {
		t.Fatalf("Header: %v", err)
	}
	return h
}

// collect runs Extract and returns the batches.
func (e *env) collect(t *testing.T, h *Header, track uint64, focus time.Duration) ([][]domain.Line, error) {
	t.Helper()
	var batches [][]domain.Line
	err := e.x.Extract(context.Background(), e.links.link, h, track, focus, func(b []domain.Line) error {
		batches = append(batches, append([]domain.Line(nil), b...))
		return nil
	})
	return batches, err
}

func flatten(batches [][]domain.Line) []domain.Line {
	var out []domain.Line
	for _, b := range batches {
		out = append(out, b...)
	}
	return out
}
