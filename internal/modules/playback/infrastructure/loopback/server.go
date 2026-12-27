// Package loopback serves debrid files to the server's own ffmpeg (plan #100, §3.5 and §12).
//
// ffmpeg never gets the debrid link: it reads
//
//	http://127.0.0.1:<port>/source/<sessionId>?k=<secret>
//
// from a listener of its own, bound to 127.0.0.1 on a random port, apart from the server's
// router and its middleware. A request is answered only when the connection itself comes from
// the loopback interface (its RemoteAddr; never X-Forwarded-For or any other header) and carries
// the session's secret. The bytes come from the session's Upstream through a file cache on disk
// with a cap per session and for all (cache.go), so what one ffmpeg downloaded a moment ago is
// served to the next one from disk. An expired link (403/410)
// is remembered for the session, so the use case can answer SOURCE_EXPIRED.
package loopback

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	httputil "seanime/internal/util/http"

	"github.com/rs/zerolog"
)

// DefaultChunk is the most bytes one upstream request asks for (8 MiB): about 6 s of a
// typical 1080p release, so a reader that stops leaves little downloaded for nothing.
const DefaultChunk = 8 << 20

// ErrBadSessionID is returned by Register for an id that can't be part of the URL.
var ErrBadSessionID = errors.New("loopback: bad session id")

// Server is the loopback listener.
type Server struct {
	ln  net.Listener
	srv *http.Server
	// chunk is the most bytes one upstream request asks for.
	chunk  int64
	logger *zerolog.Logger
	cache  *cacheStore
	// ctx ends with Close.
	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	sessions map[string]*session
}

type session struct {
	id       string
	secret   string
	upstream Upstream

	cache *sessionCache

	mu      sync.Mutex
	size    int64
	sized   bool  // size is known
	failure error // ErrSourceExpired once the link expired (sticky)
	// preparing is closed when the size request in flight ends (nil: none): the first reader
	// asks the service, the others wait for its answer without holding mu.
	preparing chan struct{}
}

// Options are where the sessions' file cache goes and its caps.
type Options struct {
	// CacheDir is the folder of the cache, on disk (the server's transcode folder): it belongs to
	// this server, and what a previous run left in it is removed. "" is a folder in the system's
	// temporary folder.
	CacheDir string
	// SessionCacheCap and TotalCacheCap are the caps (0: DefaultSessionCacheCap,
	// DefaultTotalCacheCap).
	SessionCacheCap, TotalCacheCap int64
}

// New starts the listener on 127.0.0.1 with a random port.
func New(logger *zerolog.Logger, opts Options) (*Server, error) {
	dir := opts.CacheDir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "garceslab-playback-sources")
	}
	// The pieces of a previous run (a crash, a kill) are of sessions that no longer exist.
	_ = os.RemoveAll(dir)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("loopback: listen: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{ln: ln, logger: logger, ctx: ctx, cancel: cancel, sessions: map[string]*session{}, chunk: DefaultChunk,
		cache: newCacheStore(dir, opts.SessionCacheCap, opts.TotalCacheCap)}
	s.srv = &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		// No write timeout: a segment's read lasts as long as ffmpeg keeps reading.
		ErrorLog: nil,
	}
	go func() {
		if err := s.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error().Err(err).Msg("loopback: listener stopped")
		}
	}()
	return s, nil
}

// Addr is the listener's address (127.0.0.1:<port>).
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Close stops the listener and drops every session's cache.
func (s *Server) Close() error {
	err := s.srv.Close()
	s.cancel()
	s.mu.Lock()
	sessions := s.sessions
	s.sessions = map[string]*session{}
	s.mu.Unlock()
	for _, sess := range sessions {
		sess.close()
	}
	_ = os.RemoveAll(s.cache.dir)
	return err
}

// Register opens a session and returns the URL ffmpeg reads it from. The URL holds the
// session's secret: pass it to ffmpeg only, and log it only through logging.RedactText.
func (s *Server) Register(id string, up Upstream) (string, error) {
	if !validSessionID(id) {
		return "", ErrBadSessionID
	}
	secret, err := newSecret()
	if err != nil {
		return "", err
	}
	sess := &session{id: id, secret: secret, upstream: up, cache: s.cache.session(id)}
	s.mu.Lock()
	old := s.sessions[id]
	s.sessions[id] = sess
	s.mu.Unlock()
	if old != nil {
		old.close()
	}
	return fmt.Sprintf("http://%s/source/%s?k=%s", s.Addr(), id, secret), nil
}

// Unregister ends a session: its URL stops working and its cache is removed.
func (s *Server) Unregister(id string) {
	s.mu.Lock()
	sess := s.sessions[id]
	delete(s.sessions, id)
	s.mu.Unlock()
	if sess != nil {
		sess.close()
	}
}

// Failure returns ErrSourceExpired once the session's link expired, nil otherwise.
func (s *Server) Failure(id string) error {
	s.mu.Lock()
	sess := s.sessions[id]
	s.mu.Unlock()
	if sess == nil {
		return nil
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return sess.failure
}

// validSessionID reports whether id may be part of the URL path: 1 to 64 letters, digits, "-"
// and "_".
func validSessionID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for _, c := range id {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}

func newSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("loopback: secret: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// fromLoopback reports whether the connection comes from the loopback interface. Only the
// connection's address counts: headers can be written by anyone.
func fromLoopback(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// lookup returns the session the request names, when its secret is right. Unknown sessions and
// wrong secrets get the same answer.
func (s *Server) lookup(r *http.Request) *session {
	id, ok := strings.CutPrefix(r.URL.Path, "/source/")
	if !ok || !validSessionID(id) {
		return nil
	}
	s.mu.Lock()
	sess := s.sessions[id]
	s.mu.Unlock()
	if sess == nil {
		return nil
	}
	k := r.URL.Query().Get("k")
	if subtle.ConstantTimeCompare([]byte(k), []byte(sess.secret)) != 1 {
		return nil
	}
	return sess
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !fromLoopback(r.RemoteAddr) {
		// The same answer as an unknown session, and no log line per request: nothing tells a
		// prober on another machine that this listener is the one, and nobody can fill the log.
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sess := s.lookup(r)
	if sess == nil {
		http.NotFound(w, r)
		return
	}

	size, err := sess.prepare(r.Context())
	if err != nil {
		s.answerError(w, sess, err)
		return
	}

	start, end := int64(0), size-1
	status := http.StatusOK
	if rh := r.Header.Get("Range"); rh != "" {
		ranges, err := httputil.ParseRange(rh, size)
		if err != nil || len(ranges) != 1 {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		start, end = ranges[0].Start, ranges[0].Start+ranges[0].Length-1
		status = http.StatusPartialContent
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", "video/x-matroska")
	w.Header().Set("Content-Length", fmt.Sprint(end-start+1))

	if r.Method == http.MethodHead {
		w.WriteHeader(status)
		return
	}

	// The answer is made of pieces: what is already cached is served from disk, the rest is
	// fetched in chunks of at most s.chunk bytes, so a reader that stops (ffmpeg seeking, or
	// done with its segment) leaves at most one chunk downloaded ahead. The first piece is
	// opened before the status, so a failure gets a status rather than a cut answer.
	cache := sess.cache
	p, err := s.nextPiece(r.Context(), sess, cache, start, end)
	if err != nil {
		s.answerError(w, sess, err)
		return
	}
	w.WriteHeader(status)
	for {
		ok := s.writePiece(r.Context(), w, cache, p)
		if !ok || p.end >= end {
			return
		}
		if p, err = s.nextPiece(r.Context(), sess, cache, p.end+1, end); err != nil {
			if !errors.Is(err, context.Canceled) {
				s.answerError(nil, sess, err) // too late for a status: remember and log it
			}
			return
		}
	}
}

// piece is a part of an answer: bytes start to end, from a cached piece's file (file set, at
// offset start-fileStart in it) or from the upstream (body set).
type piece struct {
	start, end int64
	file       *os.File
	fileStart  int64
	body       io.ReadCloser
}

func (s *Server) nextPiece(ctx context.Context, sess *session, cache *sessionCache, pos, end int64) (piece, error) {
	if f, fileStart, cachedEnd, ok := cache.open(pos); ok {
		return piece{start: pos, end: min(cachedEnd, end), file: f, fileStart: fileStart}, nil
	}
	chunkEnd := min(pos+s.chunk-1, end)
	body, err := sess.upstream.Open(ctx, pos, chunkEnd)
	if err != nil {
		return piece{}, err
	}
	return piece{start: pos, end: chunkEnd, body: body}, nil
}

// writePiece writes a piece to the answer (and an upstream piece to the cache too). It reports
// whether all of it was written.
func (s *Server) writePiece(ctx context.Context, w io.Writer, cache *sessionCache, p piece) bool {
	n := p.end - p.start + 1
	if p.file != nil {
		defer p.file.Close()
		_, err := io.Copy(w, io.NewSectionReader(p.file, p.start-p.fileStart, n))
		return err == nil
	}
	defer p.body.Close()
	got, err := copyAndCache(w, p.body, cache, p.start, n)
	if err != nil || got != n {
		if ctx.Err() == nil {
			s.logger.Debug().Int64("want", n).Int64("got", got).Msg("loopback: the answer was cut")
		}
		return false
	}
	return true
}

// copyAndCache copies at most n bytes of an upstream piece that starts at start to the answer,
// flushing each write, and to a new cached piece. It returns how many it copied to the answer.
// The bytes written to the cache file are kept as a piece even when the answer is cut (the
// reader went away): they are the file's. A cache file that can't be written is dropped, and the
// answer goes on without it.
func copyAndCache(w io.Writer, src io.Reader, cache *sessionCache, start, n int64) (int64, error) {
	f := cache.create(start)
	var cached int64
	defer func() {
		if f != nil {
			cache.commit(f, start, cached)
		}
	}()
	flusher, _ := w.(interface{ Flush() })
	buf := make([]byte, 32*1024)
	var copied int64
	for copied < n {
		want := min(int64(len(buf)), n-copied)
		m, readErr := src.Read(buf[:want])
		if m > 0 {
			if f != nil {
				if _, err := f.Write(buf[:m]); err != nil {
					cache.commit(f, start, cached)
					f = nil
				} else if cached += int64(m); cached == n {
					// Complete: kept before the answer's last bytes go out, so a reader that asks
					// right after this answer finds the piece (and the caps hold by then).
					cache.commit(f, start, cached)
					f = nil
				}
			}
			if _, err := w.Write(buf[:m]); err != nil {
				return copied, err
			}
			if flusher != nil {
				flusher.Flush()
			}
			copied += int64(m)
		}
		if readErr == io.EOF {
			return copied, nil
		}
		if readErr != nil {
			return copied, readErr
		}
	}
	return copied, nil
}

// answerError answers ffmpeg with a status (never the link or the upstream's text) and
// remembers an expired link.
//
// w may be nil when the answer already started: the error is then only remembered and logged.
func (s *Server) answerError(w http.ResponseWriter, sess *session, err error) {
	reply := func(text string, status int) {
		if w != nil {
			http.Error(w, text, status)
		}
	}
	switch {
	case errors.Is(err, ErrSourceExpired):
		sess.mu.Lock()
		sess.failure = ErrSourceExpired
		sess.mu.Unlock()
		s.logger.Warn().Str("session", sess.id).Msg("loopback: the episode's link expired")
		reply(CodeSourceExpired, http.StatusGone)
	case errors.Is(err, context.Canceled):
		// ffmpeg went away.
	default:
		s.logger.Warn().Str("session", sess.id).Str("error", errorText(err)).Msg("loopback: couldn't read the episode's file")
		reply(CodeSourceUnreadable, http.StatusBadGateway)
	}
}

// errorText is the error's text when it is one of this package's (they never hold a URL), else a
// generic text.
func errorText(err error) string {
	if errors.Is(err, ErrSourceUnreadable) || errors.Is(err, ErrSourceExpired) {
		return err.Error()
	}
	return "read failed"
}

// prepare returns the file's size, reading it once. The size request (which may wait minutes on
// a slow service) runs without holding the session's lock: one reader asks, the others wait for
// it or for their own request to end, and a close meanwhile isn't held up.
func (sess *session) prepare(reqCtx context.Context) (int64, error) {
	for {
		sess.mu.Lock()
		if sess.failure != nil {
			err := sess.failure
			sess.mu.Unlock()
			return 0, err
		}
		if sess.sized {
			size := sess.size
			sess.mu.Unlock()
			return size, nil
		}
		if wait := sess.preparing; wait != nil {
			sess.mu.Unlock()
			select {
			case <-wait:
				continue // the other reader is done: use its answer, or ask again if it failed
			case <-reqCtx.Done():
				return 0, reqCtx.Err()
			}
		}
		done := make(chan struct{})
		sess.preparing = done
		sess.mu.Unlock()

		size, err := sess.upstream.Size(reqCtx)

		sess.mu.Lock()
		sess.preparing = nil
		if errors.Is(err, ErrSourceExpired) && sess.failure == nil {
			// Remembered before the waiters wake: they answer it instead of asking again.
			sess.failure = ErrSourceExpired
		}
		close(done)
		if err == nil && sess.failure != nil {
			// Closed while asking.
			err = sess.failure
		}
		if err == nil {
			sess.size, sess.sized = size, true
		}
		sess.mu.Unlock()
		return size, err
	}
}

func (sess *session) close() {
	sess.mu.Lock()
	sess.failure = errors.New("loopback: session closed")
	sess.mu.Unlock()
	if sess.cache != nil {
		sess.cache.close()
	}
}
