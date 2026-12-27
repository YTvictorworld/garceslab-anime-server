package loopback

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// The debrid link's secret in these tests: it must never appear in a log line, an answer or an
// error.
const debridSecret = "FAKE-DEBRID-TOKEN-0123456789"

// fakeDebrid is a debrid file server: it answers ranged GETs for one file, at a link that holds a
// token, and can be told to answer with errors first, or to stall.
type fakeDebrid struct {
	t    *testing.T
	file []byte
	srv  *httptest.Server

	mu       sync.Mutex
	statuses []int  // answered before the file, one per request
	retry    string // Retry-After of those answers
	stall    bool
	requests []string // the Range headers it got
	bytes    int64    // file bytes it sent
}

func newFakeDebrid(t *testing.T, size int) *fakeDebrid {
	t.Helper()
	f := &fakeDebrid{t: t, file: make([]byte, size)}
	_, _ = rand.Read(f.file)
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeDebrid) link() string {
	return f.srv.URL + "/dl/episode.mkv?token=" + debridSecret
}

func (f *fakeDebrid) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("token") != debridSecret {
		http.Error(w, "no", http.StatusUnauthorized)
		return
	}
	f.mu.Lock()
	f.requests = append(f.requests, r.Header.Get("Range"))
	stall := f.stall
	var status int
	if len(f.statuses) > 0 {
		status, f.statuses = f.statuses[0], f.statuses[1:]
	}
	retry := f.retry
	f.mu.Unlock()
	if stall {
		<-r.Context().Done()
		return
	}
	if status != 0 {
		if retry != "" {
			w.Header().Set("Retry-After", retry)
		}
		http.Error(w, "upstream says no, see "+r.URL.String(), status) // a body that names the link
		return
	}
	var start, end int64
	if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil {
		w.Header().Set("Content-Length", strconv.Itoa(len(f.file)))
		_, _ = w.Write(f.file)
		return
	}
	end = min(end, int64(len(f.file))-1)
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(f.file)))
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	w.WriteHeader(http.StatusPartialContent)
	n, _ := w.Write(f.file[start : end+1])
	f.mu.Lock()
	f.bytes += int64(n)
	f.mu.Unlock()
}

func (f *fakeDebrid) sent() (int64, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bytes, append([]string(nil), f.requests...)
}

// newServer starts a loopback server that logs into the returned buffer.
func newServer(t *testing.T) (*Server, *syncBuffer) {
	t.Helper()
	logs := &syncBuffer{}
	logger := zerolog.New(logs).Level(zerolog.TraceLevel)
	s, err := New(&logger, Options{CacheDir: filepath.Join(t.TempDir(), "sources")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s, logs
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// fastUpstream is an HTTPUpstream that records its waits instead of sleeping.
func fastUpstream(link string) (*HTTPUpstream, *[]time.Duration) {
	u := NewHTTPUpstream(link, nil, nil)
	var waits []time.Duration
	var mu sync.Mutex
	u.sleep = func(ctx context.Context, d time.Duration) error {
		mu.Lock()
		waits = append(waits, d)
		mu.Unlock()
		return ctx.Err()
	}
	return u, &waits
}

type answer struct {
	status int
	header http.Header
	body   []byte
}

func get(t *testing.T, rawURL, rangeHeader, method string) answer {
	t.Helper()
	req, err := http.NewRequest(method, rawURL, nil)
	require.NoError(t, err)
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return answer{resp.StatusCode, resp.Header, body}
}

func TestServer_ListensOnLoopbackOnly(t *testing.T) {
	s, _ := newServer(t)
	host, port, err := splitAddr(s.Addr())
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", host)
	require.NotEqual(t, "0", port)

	u, err := s.Register("session-1", NewHTTPUpstream("http://192.0.2.1/x", nil, nil))
	require.NoError(t, err)
	parsed, err := url.Parse(u)
	require.NoError(t, err)
	require.Equal(t, s.Addr(), parsed.Host)
	require.Equal(t, "/source/session-1", parsed.Path)
	require.Len(t, parsed.Query().Get("k"), 64, "a 256-bit secret")
	require.NotContains(t, u, "192.0.2.1", "the upstream link is not in ffmpeg's URL")
}

func splitAddr(a string) (string, string, error) {
	i := strings.LastIndexByte(a, ':')
	if i < 0 {
		return "", "", fmt.Errorf("no port in %q", a)
	}
	return a[:i], a[i+1:], nil
}

func TestServer_ServesRanges(t *testing.T) {
	debrid := newFakeDebrid(t, 300_000)
	s, _ := newServer(t)
	up, _ := fastUpstream(debrid.link())
	u, err := s.Register("s1", up)
	require.NoError(t, err)

	a := get(t, u, "", http.MethodGet)
	require.Equal(t, http.StatusOK, a.status)
	require.Equal(t, debrid.file, a.body)

	a = get(t, u, "bytes=100-199", http.MethodGet)
	require.Equal(t, http.StatusPartialContent, a.status)
	require.Equal(t, "bytes 100-199/300000", a.header.Get("Content-Range"))
	require.Equal(t, debrid.file[100:200], a.body)

	a = get(t, u, "bytes=299000-", http.MethodGet) // what ffmpeg sends
	require.Equal(t, http.StatusPartialContent, a.status)
	require.Equal(t, "bytes 299000-299999/300000", a.header.Get("Content-Range"))
	require.Equal(t, debrid.file[299000:], a.body)

	a = get(t, u, "", http.MethodHead)
	require.Equal(t, http.StatusOK, a.status)
	require.Equal(t, "300000", a.header.Get("Content-Length"))
	require.Equal(t, "bytes", a.header.Get("Accept-Ranges"))

	a = get(t, u, "bytes=400000-", http.MethodGet)
	require.Equal(t, http.StatusRequestedRangeNotSatisfiable, a.status)

	a = get(t, u, "", http.MethodPost)
	require.Equal(t, http.StatusMethodNotAllowed, a.status)
}

// What one reader downloaded is served to the next from the cache: two ffmpeg processes reading
// the same part of the file download it once.
func TestServer_OneDownloadForTwoReaders(t *testing.T) {
	debrid := newFakeDebrid(t, 1_000_000)
	s, _ := newServer(t)
	up, _ := fastUpstream(debrid.link())
	u, err := s.Register("s1", up)
	require.NoError(t, err)

	a := get(t, u, "bytes=0-499999", http.MethodGet)
	require.Equal(t, debrid.file[:500_000], a.body)
	sentAfterFirst, _ := debrid.sent()

	b := get(t, u, "bytes=0-499999", http.MethodGet)
	require.Equal(t, debrid.file[:500_000], b.body)
	sentAfterSecond, _ := debrid.sent()
	require.Equal(t, sentAfterFirst, sentAfterSecond, "the second reader was served from the cache")

	// A read that starts in the cached part fetches only what follows it.
	c := get(t, u, "bytes=400000-599999", http.MethodGet)
	require.Equal(t, debrid.file[400_000:600_000], c.body)
	sent, ranges := debrid.sent()
	require.Equal(t, sentAfterSecond+100_000, sent)
	require.Equal(t, "bytes=500000-599999", ranges[len(ranges)-1])
}

func TestServer_RetriesWhenTheServiceSaysWait(t *testing.T) {
	debrid := newFakeDebrid(t, 10_000)
	debrid.statuses = []int{http.StatusTooManyRequests, http.StatusTooManyRequests}
	debrid.retry = "2"
	s, _ := newServer(t)
	up, waits := fastUpstream(debrid.link())
	u, err := s.Register("s1", up)
	require.NoError(t, err)

	a := get(t, u, "bytes=0-99", http.MethodGet)
	require.Equal(t, http.StatusPartialContent, a.status)
	require.Equal(t, debrid.file[:100], a.body)
	require.Equal(t, []time.Duration{2 * time.Second, 2 * time.Second}, *waits, "Retry-After was followed")

	// A Retry-After longer than MaxWait is shortened; without one, the wait doubles.
	debrid.mu.Lock()
	debrid.statuses = []int{http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusBadGateway}
	debrid.retry = ""
	debrid.mu.Unlock()
	*waits = nil
	up.Backoff = time.Second
	_, err = up.Open(context.Background(), 0, 9)
	require.NoError(t, err)
	require.Equal(t, []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}, *waits)

	debrid.mu.Lock()
	debrid.statuses = []int{http.StatusTooManyRequests}
	debrid.retry = "120"
	debrid.mu.Unlock()
	*waits = nil
	_, err = up.Open(context.Background(), 0, 9)
	require.NoError(t, err)
	require.Equal(t, []time.Duration{10 * time.Second}, *waits)
}

func TestServer_GivesUpAfterTheAttempts(t *testing.T) {
	debrid := newFakeDebrid(t, 10_000)
	s, _ := newServer(t)
	up, _ := fastUpstream(debrid.link())
	u, err := s.Register("s1", up)
	require.NoError(t, err)
	require.Equal(t, http.StatusPartialContent, get(t, u, "bytes=0-9", http.MethodGet).status)

	debrid.mu.Lock()
	debrid.statuses = []int{500, 500, 500, 500}
	debrid.mu.Unlock()
	a := get(t, u, "bytes=5000-5999", http.MethodGet)
	require.Equal(t, http.StatusBadGateway, a.status)
	require.Equal(t, CodeSourceUnreadable+"\n", string(a.body))
	require.NoError(t, s.Failure("s1"), "a failing service is not an expired link")
	_, ranges := debrid.sent()
	require.Len(t, ranges, 1+1+4, "size, first read, four attempts")
}

func TestServer_ExpiredLink(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusGone} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			debrid := newFakeDebrid(t, 10_000)
			s, _ := newServer(t)
			up, _ := fastUpstream(debrid.link())
			u, err := s.Register("s1", up)
			require.NoError(t, err)
			require.Equal(t, http.StatusPartialContent, get(t, u, "bytes=0-9", http.MethodGet).status)

			debrid.mu.Lock()
			debrid.statuses = []int{status}
			debrid.mu.Unlock()
			a := get(t, u, "bytes=5000-5999", http.MethodGet)
			require.Equal(t, http.StatusGone, a.status)
			require.Equal(t, CodeSourceExpired+"\n", string(a.body))
			require.ErrorIs(t, s.Failure("s1"), ErrSourceExpired)

			// It stays expired, without asking the service again.
			_, before := debrid.sent()
			require.Equal(t, http.StatusGone, get(t, u, "bytes=0-9", http.MethodGet).status)
			_, after := debrid.sent()
			require.Equal(t, len(before), len(after))
		})
	}

	// Expired before the first byte (the size probe).
	debrid := newFakeDebrid(t, 10_000)
	debrid.statuses = []int{http.StatusGone}
	s, _ := newServer(t)
	up, _ := fastUpstream(debrid.link())
	u, err := s.Register("s1", up)
	require.NoError(t, err)
	require.Equal(t, http.StatusGone, get(t, u, "bytes=0-9", http.MethodGet).status)
	require.ErrorIs(t, s.Failure("s1"), ErrSourceExpired)
}

func TestServer_StalledService(t *testing.T) {
	debrid := newFakeDebrid(t, 10_000)
	debrid.stall = true
	s, _ := newServer(t)
	client := &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: 200 * time.Millisecond}}
	up := NewHTTPUpstream(debrid.link(), client, nil)
	up.Attempts = 2
	up.sleep = func(ctx context.Context, d time.Duration) error { return ctx.Err() }
	u, err := s.Register("s1", up)
	require.NoError(t, err)

	start := time.Now()
	a := get(t, u, "bytes=0-9", http.MethodGet)
	require.Equal(t, http.StatusBadGateway, a.status)
	require.Less(t, time.Since(start), 5*time.Second)
	require.NoError(t, s.Failure("s1"))
}

func TestServer_RefusesWhatIsntFromThisMachine(t *testing.T) {
	debrid := newFakeDebrid(t, 10_000)
	s, logs := newServer(t)
	up, _ := fastUpstream(debrid.link())
	u, err := s.Register("s1", up)
	require.NoError(t, err)
	parsed, _ := url.Parse(u)

	// A connection from elsewhere is refused, whatever its headers claim.
	for _, remote := range []string{"192.0.2.10:5555", "100.64.0.7:5555", "[2001:db8::1]:5555", "garbage"} {
		req := httptest.NewRequest(http.MethodGet, parsed.RequestURI(), nil)
		req.RemoteAddr = remote
		req.Header.Set("X-Forwarded-For", "127.0.0.1")
		req.Header.Set("X-Real-IP", "127.0.0.1")
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		require.Equal(t, http.StatusNotFound, rec.Code, remote)
		// The same answer as an unknown session: nothing says this listener is the one.
		unknown := httptest.NewRecorder()
		s.ServeHTTP(unknown, httptest.NewRequest(http.MethodGet, "/source/nobody?k=x", nil))
		require.Equal(t, unknown.Body.String(), rec.Body.String(), remote)
	}
	require.Empty(t, logs.String(), "a refused request writes no log line")
	// From this machine, headers that claim another address change nothing.
	for _, remote := range []string{"127.0.0.1:5555", "[::1]:5555"} {
		req := httptest.NewRequest(http.MethodGet, parsed.RequestURI(), nil)
		req.RemoteAddr = remote
		req.Header.Set("X-Forwarded-For", "192.0.2.10")
		req.Header.Set("Range", "bytes=0-9")
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		require.Equal(t, http.StatusPartialContent, rec.Code, remote)
	}
}

func TestServer_SecretAndSessions(t *testing.T) {
	debrid := newFakeDebrid(t, 10_000)
	s, _ := newServer(t)
	up, _ := fastUpstream(debrid.link())
	u1, err := s.Register("s1", up)
	require.NoError(t, err)
	u2, err := s.Register("s2", up)
	require.NoError(t, err)
	p1, _ := url.Parse(u1)
	p2, _ := url.Parse(u2)
	base := "http://" + s.Addr()

	notFound := get(t, base+"/source/nope?k="+p1.Query().Get("k"), "", http.MethodGet)
	require.Equal(t, http.StatusNotFound, notFound.status)
	for name, raw := range map[string]string{
		"no secret":              base + "/source/s1",
		"wrong secret":           base + "/source/s1?k=" + strings.Repeat("0", 64),
		"another session's":      base + "/source/s1?k=" + p2.Query().Get("k"),
		"secret in another case": base + "/source/s1?k=" + strings.ToUpper(p1.Query().Get("k")),
		"bad id":                 base + "/source/..%2Fetc?k=" + p1.Query().Get("k"),
		"other path":             base + "/s1?k=" + p1.Query().Get("k"),
	} {
		a := get(t, raw, "", http.MethodGet)
		require.Equal(t, notFound.status, a.status, name)
		require.Equal(t, notFound.body, a.body, "%s: the same answer as an unknown session", name)
	}

	// Registering an id again replaces its secret; unregistering ends it.
	u1b, err := s.Register("s1", up)
	require.NoError(t, err)
	require.NotEqual(t, u1, u1b)
	require.Equal(t, http.StatusNotFound, get(t, u1, "bytes=0-9", http.MethodGet).status)
	require.Equal(t, http.StatusPartialContent, get(t, u1b, "bytes=0-9", http.MethodGet).status)
	s.Unregister("s1")
	require.Equal(t, http.StatusNotFound, get(t, u1b, "bytes=0-9", http.MethodGet).status)
	require.Equal(t, http.StatusPartialContent, get(t, u2, "bytes=0-9", http.MethodGet).status, "the other session goes on")

	for _, id := range []string{"", "a/b", "a b", "../x", strings.Repeat("a", 65), "é"} {
		_, err := s.Register(id, up)
		require.ErrorIs(t, err, ErrBadSessionID, id)
	}
}

// Neither the debrid link (its token) nor the session's secret reaches a log line, an answer or
// an error, in any of the paths above.
func TestServer_SecretsNeverLeak(t *testing.T) {
	debrid := newFakeDebrid(t, 50_000)
	s, logs := newServer(t)
	up, _ := fastUpstream(debrid.link())
	u, err := s.Register("s1", up)
	require.NoError(t, err)
	k, _ := url.Parse(u)
	secret := k.Query().Get("k")

	var bodies []byte
	collect := func(a answer) { bodies = append(bodies, a.body...) }
	collect(get(t, u, "bytes=0-99", http.MethodGet))
	for _, status := range []int{429, 500, 502, 503, 404, 401, 403} {
		debrid.mu.Lock()
		debrid.statuses = []int{status, status, status, status}
		debrid.retry = "1"
		debrid.mu.Unlock()
		collect(get(t, u, "bytes=1000-1999", http.MethodGet))
	}
	req := httptest.NewRequest(http.MethodGet, k.RequestURI(), nil)
	req.RemoteAddr = "192.0.2.1:1"
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	bodies = append(bodies, rec.Body.Bytes()...)

	// A connection failure: Go's error names the URL.
	debrid.srv.Close()
	_, openErr := NewHTTPUpstream(debrid.link(), nil, nil).Open(context.Background(), 0, 9)
	require.ErrorIs(t, openErr, ErrSourceUnreadable)
	up2 := NewHTTPUpstream(debrid.link(), nil, nil)
	up2.Attempts = 1
	u2, err := s.Register("s2", up2)
	require.NoError(t, err)
	collect(get(t, u2, "bytes=0-9", http.MethodGet))

	everything := logs.String() + string(bodies) + openErr.Error()
	require.NotEmpty(t, logs.String())
	for _, leak := range []string{debridSecret, "/dl/episode.mkv", secret} {
		require.NotContains(t, everything, leak)
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	cases := map[string]time.Duration{
		"":                              0,
		"3":                             3 * time.Second,
		" 10 ":                          10 * time.Second,
		"-1":                            0,
		"soon":                          0,
		"Fri, 25 Dec 2026 12:00:30 GMT": 30 * time.Second,
		"Fri, 25 Dec 2026 11:59:00 GMT": 0, // in the past
	}
	for in, want := range cases {
		require.Equal(t, want, parseRetryAfter(in, now), in)
	}
}

// The upstream is read in chunks, and each piece checks the cache again: a part another reader
// already downloaded is served from disk in the middle of an answer.
func TestServer_ChunksAndCachedPiecesInTheMiddle(t *testing.T) {
	debrid := newFakeDebrid(t, 6_000)
	s, _ := newServer(t)
	s.chunk = 1000
	up, _ := fastUpstream(debrid.link())
	u, err := s.Register("s1", up)
	require.NoError(t, err)

	require.Equal(t, debrid.file[2000:3000], get(t, u, "bytes=2000-2999", http.MethodGet).body)
	a := get(t, u, "bytes=0-4999", http.MethodGet)
	require.Equal(t, http.StatusPartialContent, a.status)
	require.Equal(t, debrid.file[:5000], a.body)
	_, ranges := debrid.sent()
	require.Equal(t, []string{"bytes=0-0", "bytes=2000-2999", "bytes=0-999", "bytes=1000-1999", "bytes=3000-3999", "bytes=4000-4999"}, ranges)

	// The whole file, open-ended like ffmpeg asks: one chunk at a time, the cached ones skipped.
	a = get(t, u, "bytes=0-", http.MethodGet)
	require.Equal(t, debrid.file, a.body)
	_, ranges = debrid.sent()
	require.Equal(t, "bytes=5000-5999", ranges[len(ranges)-1])
	require.Len(t, ranges, 7)
}

// An expired link in the middle of an answer cuts it and is remembered.
func TestServer_ExpiresInTheMiddle(t *testing.T) {
	debrid := newFakeDebrid(t, 3_000)
	s, _ := newServer(t)
	s.chunk = 1000
	up, _ := fastUpstream(debrid.link())
	u, err := s.Register("s1", up)
	require.NoError(t, err)
	require.Equal(t, http.StatusPartialContent, get(t, u, "bytes=0-999", http.MethodGet).status)

	debrid.mu.Lock()
	debrid.statuses = []int{0, http.StatusGone} // the second chunk of the next answer
	debrid.mu.Unlock()
	// A status of 0 lets the first chunk through.
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	req.Header.Set("Range", "bytes=1000-2999")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	require.Equal(t, http.StatusPartialContent, resp.StatusCode)
	require.Less(t, len(body), 2000, "the answer was cut")
	require.ErrorIs(t, s.Failure("s1"), ErrSourceExpired)
}

// A service that answers a ranged request with another part of the file (a 206 whose
// Content-Range starts elsewhere) is an error: those bytes would be cached at the wrong offset
// and served to every later reader.
func TestServer_RefusesAnAnswerForAnotherPartOfTheFile(t *testing.T) {
	file := make([]byte, 10_000)
	_, _ = rand.Read(file)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var start, end int64
		_, _ = fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end)
		end = min(end, int64(len(file))-1)
		if start > 0 {
			start, end = 0, min(end-start, int64(len(file))-1) // always the file's start
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(file)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(file[start : end+1])
	}))
	t.Cleanup(srv.Close)
	s, _ := newServer(t)
	up, _ := fastUpstream(srv.URL + "/f.mkv")
	u, err := s.Register("s1", up)
	require.NoError(t, err)

	a := get(t, u, "bytes=5000-5099", http.MethodGet)
	require.Equal(t, http.StatusBadGateway, a.status)
	// Nothing misplaced was cached: the start is still served right, and 5000.. still fails.
	a = get(t, u, "bytes=0-99", http.MethodGet)
	require.Equal(t, http.StatusPartialContent, a.status)
	require.Equal(t, file[:100], a.body)
	a = get(t, u, "bytes=5000-5099", http.MethodGet)
	require.NotEqual(t, file[5000:5100], a.body)

	for _, v := range []string{"", "bytes */10000", "bytes x-9/10", "items 0-9/10"} {
		_, ok := contentRangeStart(v)
		require.False(t, ok, v)
	}
	n, ok := contentRangeStart("bytes 42-99/100")
	require.True(t, ok)
	require.EqualValues(t, 42, n)
}

// blockingUpstream answers Size only when released, and counts the calls.
type blockingUpstream struct {
	release chan struct{}
	mu      sync.Mutex
	calls   int
	file    []byte
	expired bool // Size answers ErrSourceExpired once released
}

func (b *blockingUpstream) Size(ctx context.Context) (int64, error) {
	b.mu.Lock()
	b.calls++
	expired := b.expired
	b.mu.Unlock()
	select {
	case <-b.release:
		if expired {
			return 0, ErrSourceExpired
		}
		return int64(len(b.file)), nil
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

func (b *blockingUpstream) Open(_ context.Context, start, end int64) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(b.file[start : end+1])), nil
}

// Asking the service for the file's size (minutes on a slow one) holds no lock: the readers that
// come meanwhile wait for that one answer (one request, not one each), a reader that gives up
// stops waiting, and ending the session isn't held up.
func TestServer_SizeRequestHoldsNoLock(t *testing.T) {
	up := &blockingUpstream{release: make(chan struct{}), file: bytes.Repeat([]byte("x"), 1000)}
	s, _ := newServer(t)
	u, err := s.Register("s1", up)
	require.NoError(t, err)
	_, err = s.Register("s2", up)
	require.NoError(t, err)

	results := make(chan int, 2)
	for range 2 {
		go func() {
			req, _ := http.NewRequest(http.MethodGet, u, nil)
			req.Header.Set("Range", "bytes=0-9")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				results <- 0
				return
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			results <- resp.StatusCode
		}()
	}
	require.Eventually(t, func() bool {
		up.mu.Lock()
		defer up.mu.Unlock()
		return up.calls == 1
	}, 5*time.Second, 5*time.Millisecond)

	// A reader that gives up stops waiting.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	_, err = http.DefaultClient.Do(req)
	require.Error(t, err)

	close(up.release)
	require.Equal(t, http.StatusPartialContent, <-results)
	require.Equal(t, http.StatusPartialContent, <-results)
	up.mu.Lock()
	require.Equal(t, 1, up.calls, "one size request for the readers that waited")
	up.mu.Unlock()
}

// Ending a session while its size request is in flight returns at once, and the cache made from
// the late answer doesn't outlive the session.
func TestServer_UnregisterDuringSizeRequest(t *testing.T) {
	up := &blockingUpstream{release: make(chan struct{}), file: bytes.Repeat([]byte("x"), 1000)}
	s, _ := newServer(t)
	u, err := s.Register("s1", up)
	require.NoError(t, err)
	status := make(chan int, 1)
	go func() {
		resp, err := http.Get(u)
		if err != nil {
			status <- 0
			return
		}
		resp.Body.Close()
		status <- resp.StatusCode
	}()
	require.Eventually(t, func() bool {
		up.mu.Lock()
		defer up.mu.Unlock()
		return up.calls == 1
	}, 5*time.Second, 5*time.Millisecond)

	done := make(chan struct{})
	go func() { s.Unregister("s1"); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Unregister waited for the size request")
	}
	close(up.release)
	require.Equal(t, http.StatusBadGateway, <-status)
}

// An expired link found by the size request is remembered before the readers waiting for that
// request wake up: they answer it at once instead of asking the service again.
func TestServer_WaitersSeeAnExpiredLinkWithoutAskingAgain(t *testing.T) {
	up := &blockingUpstream{release: make(chan struct{}), file: []byte("x"), expired: true}
	s, _ := newServer(t)
	u, err := s.Register("s1", up)
	require.NoError(t, err)
	statuses := make(chan int, 3)
	for range 3 {
		go func() {
			resp, err := http.Get(u)
			if err != nil {
				statuses <- 0
				return
			}
			resp.Body.Close()
			statuses <- resp.StatusCode
		}()
	}
	require.Eventually(t, func() bool {
		up.mu.Lock()
		defer up.mu.Unlock()
		return up.calls == 1
	}, 5*time.Second, 5*time.Millisecond)
	time.Sleep(50 * time.Millisecond) // the other two are waiting for that request
	close(up.release)
	for range 3 {
		require.Equal(t, http.StatusGone, <-statuses)
	}
	up.mu.Lock()
	require.Equal(t, 1, up.calls, "the waiters didn't ask again")
	up.mu.Unlock()
	require.ErrorIs(t, s.Failure("s1"), ErrSourceExpired)
}

// The same at the session's level, without the answer path (which also remembers it, a moment
// later): the size request's own expiry is what the waiters see.
func TestSessionPrepareRemembersAnExpiredLinkForItsWaiters(t *testing.T) {
	up := &blockingUpstream{release: make(chan struct{}), file: []byte("x"), expired: true}
	sess := &session{id: "s1", upstream: up}
	errs := make(chan error, 3)
	for range 3 {
		go func() {
			_, err := sess.prepare(context.Background())
			errs <- err
		}()
	}
	require.Eventually(t, func() bool {
		up.mu.Lock()
		defer up.mu.Unlock()
		return up.calls == 1
	}, 5*time.Second, 5*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	close(up.release)
	for range 3 {
		require.ErrorIs(t, <-errs, ErrSourceExpired)
	}
	up.mu.Lock()
	require.Equal(t, 1, up.calls)
	up.mu.Unlock()
}
