package extract

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// fetcher does the Range reads of one Header/Extract call: one request at a time, at least
// minInterval between request starts, backoff on 429/503/network errors, a fresh link on
// 403/410. It never puts the URL in errors or logs.
type fetcher struct {
	x    *Extractor
	link Link

	url     string
	release func()

	started   bool
	lastStart time.Time
	backoff   time.Duration

	// size is the file size from Content-Range (-1 until known).
	size int64

	// beforeRequest runs before every request (the extractor flushes its pending lines, so
	// they reach the caller while the next read waits for its turn).
	beforeRequest func() error

	// stats
	requests int
	bytes    int64
}

func (x *Extractor) newFetcher(link Link) *fetcher {
	return &fetcher{x: x, link: link, size: -1}
}

// close releases the current link.
func (f *fetcher) close() {
	if f.release != nil {
		f.release()
	}
	f.release = nil
	f.url = ""
}

// refresh drops the current link and opens a fresh one.
func (f *fetcher) refresh(ctx context.Context) error {
	f.close()
	u, rel, err := f.link(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("extract: open link: %w", err)
	}
	if u == "" {
		if rel != nil {
			rel()
		}
		return errors.New("extract: open link: empty link")
	}
	f.url, f.release = u, rel
	return nil
}

// read returns the bytes [off, off+n) of the file. It is shorter only at the end of the file
// (empty past the end).
// read returns n bytes at off (fewer only at the end of the file). A server or CDN that answers
// a range with fewer bytes than asked is asked again for the rest: a short answer is not the
// end of the file.
func (f *fetcher) read(ctx context.Context, off, n int64) ([]byte, error) {
	var out []byte
	for n > 0 {
		data, err := f.readOnce(ctx, off, n)
		if err != nil {
			return nil, err
		}
		out = append(out, data...)
		if len(data) == 0 || int64(len(data)) >= n || f.size < 0 || off+int64(len(data)) >= f.size {
			return out, nil
		}
		off += int64(len(data))
		n -= int64(len(data))
	}
	return out, nil
}

func (f *fetcher) readOnce(ctx context.Context, off, n int64) ([]byte, error) {
	if n <= 0 || off < 0 {
		return nil, nil
	}
	if f.size >= 0 {
		if off >= f.size {
			return nil, nil
		}
		if off+n > f.size {
			n = f.size - off
		}
	}
	if f.beforeRequest != nil {
		if err := f.beforeRequest(); err != nil {
			return nil, err
		}
	}
	refreshes := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if f.url == "" {
			if err := f.refresh(ctx); err != nil {
				return nil, err
			}
		}
		if err := f.pace(ctx); err != nil {
			return nil, err
		}
		data, retry, err := f.do(ctx, off, n)
		switch {
		case err == nil:
			f.backoff = 0
			f.bytes += int64(len(data))
			return data, nil
		case retry == retryLink:
			refreshes++
			if refreshes > maxLinkRefreshes {
				return nil, ErrLinkRejected
			}
			f.x.log.Debug().Int("attempt", refreshes).Msg("link rejected, opening a fresh one")
			if err := f.refresh(ctx); err != nil {
				return nil, err
			}
		case retry == retryWait:
			var wait time.Duration
			var ra retryAfterError
			if errors.As(err, &ra) && ra.wait >= 0 {
				wait = ra.wait
			} else {
				wait = f.nextBackoff()
			}
			f.x.log.Debug().Dur("wait", wait).Str("reason", err.Error()).Msg("backing off")
			if err := f.x.clock.Sleep(ctx, wait); err != nil {
				return nil, err
			}
		default:
			return nil, err
		}
	}
}

// nextBackoff is 10 s, then double each time, up to maxBackoff.
func (f *fetcher) nextBackoff() time.Duration {
	if f.backoff <= 0 {
		f.backoff = firstBackoff
	} else {
		f.backoff *= 2
	}
	if f.backoff > f.x.maxBackoff {
		f.backoff = f.x.maxBackoff
	}
	return f.backoff
}

// pace waits until minInterval has passed since the previous request started.
func (f *fetcher) pace(ctx context.Context) error {
	now := f.x.clock.Now()
	if f.started {
		if wait := f.x.minInterval - now.Sub(f.lastStart); wait > 0 {
			if err := f.x.clock.Sleep(ctx, wait); err != nil {
				return err
			}
			now = f.x.clock.Now()
		}
	}
	f.started = true
	f.lastStart = now
	return nil
}

type retryKind int

const (
	retryNone retryKind = iota
	retryWait
	retryLink
)

// retryAfterError carries the server's Retry-After (wait < 0: none).
type retryAfterError struct {
	status int
	wait   time.Duration
}

func (e retryAfterError) Error() string { return fmt.Sprintf("HTTP %d", e.status) }

// networkError hides the URL that net/http puts in its errors.
type networkError struct{ kind string }

func (e networkError) Error() string { return "network error (" + e.kind + ")" }

func classifyNetErr(err error) networkError {
	var ne net.Error
	switch {
	case errors.As(err, &ne) && ne.Timeout():
		return networkError{"timeout"}
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return networkError{"connection closed"}
	}
	return networkError{"connection"}
}

// do performs one request.
func (f *fetcher) do(ctx context.Context, off, n int64) ([]byte, retryKind, error) {
	f.requests++
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.url, nil)
	if err != nil {
		return nil, retryNone, errors.New("extract: invalid link")
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+n-1))
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := f.x.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, retryNone, ctx.Err()
		}
		return nil, retryWait, classifyNetErr(err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusPartialContent:
	case http.StatusOK:
		return nil, retryNone, ErrNoRange
	case http.StatusRequestedRangeNotSatisfiable:
		if total := parseTotal(resp.Header.Get("Content-Range")); total >= 0 {
			f.size = total
		}
		return nil, retryNone, nil
	case http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusGatewayTimeout:
		drain(resp.Body)
		return nil, retryWait, retryAfterError{status: resp.StatusCode, wait: f.retryAfter(resp.Header.Get("Retry-After"))}
	case http.StatusForbidden, http.StatusGone:
		drain(resp.Body)
		return nil, retryLink, fmt.Errorf("HTTP %d", resp.StatusCode)
	default:
		drain(resp.Body)
		return nil, retryNone, fmt.Errorf("%w %d", ErrHTTPStatus, resp.StatusCode)
	}

	start, end, total, ok := parseContentRange(resp.Header.Get("Content-Range"))
	if !ok || start != off || end < start {
		return nil, retryNone, fmt.Errorf("%w: the server answered another range", ErrNoRange)
	}
	if total >= 0 {
		f.size = total
	}
	want := end - start + 1
	if want > n {
		want = n
	}
	buf := make([]byte, want)
	if _, err := io.ReadFull(resp.Body, buf); err != nil {
		if ctx.Err() != nil {
			return nil, retryNone, ctx.Err()
		}
		return nil, retryWait, classifyNetErr(err)
	}
	return buf, retryNone, nil
}

// retryAfter parses Retry-After (seconds or an HTTP date); -1 if absent or invalid.
func (f *fetcher) retryAfter(v string) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return -1
	}
	var d time.Duration
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil {
		if secs < 0 {
			return -1
		}
		d = time.Duration(secs) * time.Second
	} else if t, err := http.ParseTime(v); err == nil {
		d = t.Sub(f.x.clock.Now())
		if d < 0 {
			d = 0
		}
	} else {
		return -1
	}
	if d > maxRetryAfter {
		d = maxRetryAfter
	}
	return d
}

// parseContentRange parses "bytes start-end/total" (total -1 when "*").
func parseContentRange(v string) (start, end, total int64, ok bool) {
	v = strings.TrimSpace(v)
	rest, found := strings.CutPrefix(v, "bytes ")
	if !found {
		return 0, 0, 0, false
	}
	rng, tot, found := strings.Cut(rest, "/")
	if !found {
		return 0, 0, 0, false
	}
	a, b, found := strings.Cut(rng, "-")
	if !found {
		return 0, 0, 0, false
	}
	var err error
	if start, err = strconv.ParseInt(a, 10, 64); err != nil {
		return 0, 0, 0, false
	}
	if end, err = strconv.ParseInt(b, 10, 64); err != nil {
		return 0, 0, 0, false
	}
	total = -1
	if tot != "*" {
		if total, err = strconv.ParseInt(tot, 10, 64); err != nil {
			return 0, 0, 0, false
		}
	}
	return start, end, total, true
}

// parseTotal parses the total of "bytes */total" (416 answers); -1 if unknown.
func parseTotal(v string) int64 {
	_, tot, found := strings.Cut(v, "/")
	if !found {
		return -1
	}
	n, err := strconv.ParseInt(strings.TrimSpace(tot), 10, 64)
	if err != nil {
		return -1
	}
	return n
}

// drain reads a little of an error body so the connection can be reused.
func drain(r io.Reader) {
	_, _ = io.CopyN(io.Discard, r, 4<<10)
}
