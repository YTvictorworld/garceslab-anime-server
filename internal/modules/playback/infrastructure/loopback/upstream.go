package loopback

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Upstream is where a session's bytes come from: the debrid file.
type Upstream interface {
	// Size returns the file's length in bytes.
	Size(ctx context.Context) (int64, error)
	// Open returns the bytes from start to end, both included.
	Open(ctx context.Context, start, end int64) (io.ReadCloser, error)
}

var (
	// ErrSourceExpired is returned when the debrid link no longer works (403 or 410): the use
	// case answers SOURCE_EXPIRED ("The link to this episode expired. Press play again.").
	ErrSourceExpired = errors.New("the link to this episode expired")
	// ErrSourceUnreadable is returned when the file couldn't be read for another reason: the use
	// case answers SOURCE_UNREADABLE.
	ErrSourceUnreadable = errors.New("the episode's file couldn't be read")
)

// The error codes of the plan's API (section 8.5) these errors map to.
const (
	CodeSourceExpired    = "SOURCE_EXPIRED"
	CodeSourceUnreadable = "SOURCE_UNREADABLE"
)

// HTTPUpstream reads a file with ranged GET requests. Its errors never contain the URL (a
// debrid link carries the account's key): they are ErrSourceExpired or ErrSourceUnreadable
// with the HTTP status or a generic cause.
type HTTPUpstream struct {
	url     string
	client  *http.Client
	headers http.Header
	// Attempts is how many times a request is tried when the service answers 429 or 5xx or the
	// connection fails.
	Attempts int
	// MaxWait caps one wait between attempts (a Retry-After longer than this is shortened).
	MaxWait time.Duration
	// Backoff is the first wait when the service doesn't say how long; it doubles each time.
	Backoff time.Duration
	// sleep waits d or until ctx ends (tests replace it).
	sleep func(ctx context.Context, d time.Duration) error
}

// NewHTTPUpstream reads url with client (nil: a client that gives up on an answer's headers
// after 30 s; the body is read for as long as the request's context lasts).
func NewHTTPUpstream(url string, client *http.Client, headers http.Header) *HTTPUpstream {
	if client == nil {
		client = &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			ResponseHeaderTimeout: 30 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			MaxIdleConnsPerHost:   4,
		}}
	}
	return &HTTPUpstream{
		url:      url,
		client:   client,
		headers:  headers.Clone(),
		Attempts: 4,
		MaxWait:  10 * time.Second,
		Backoff:  500 * time.Millisecond,
		sleep:    sleepCtx,
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Size asks for the first byte and reads the length from Content-Range (HEAD isn't answered
// the same way by every service).
func (u *HTTPUpstream) Size(ctx context.Context) (int64, error) {
	resp, err := u.get(ctx, 0, 0)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<10))
	if resp.StatusCode == http.StatusOK && resp.ContentLength > 0 {
		return resp.ContentLength, nil // the service ignored the range
	}
	cr := resp.Header.Get("Content-Range")
	slash := strings.LastIndexByte(cr, '/')
	if slash < 0 {
		return 0, fmt.Errorf("%w: no file length in the answer", ErrSourceUnreadable)
	}
	n, err := strconv.ParseInt(cr[slash+1:], 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%w: no file length in the answer", ErrSourceUnreadable)
	}
	return n, nil
}

// Open returns the bytes from start to end, both included.
func (u *HTTPUpstream) Open(ctx context.Context, start, end int64) (io.ReadCloser, error) {
	resp, err := u.get(ctx, start, end)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK && start > 0 {
		resp.Body.Close()
		return nil, fmt.Errorf("%w: the service doesn't answer ranged requests", ErrSourceUnreadable)
	}
	if resp.StatusCode == http.StatusPartialContent {
		// The bytes are written to the cache at the offset asked for: an answer that starts
		// elsewhere would put the wrong bytes there for every later reader.
		if got, ok := contentRangeStart(resp.Header.Get("Content-Range")); !ok || got != start {
			resp.Body.Close()
			return nil, fmt.Errorf("%w: the service answered another part of the file", ErrSourceUnreadable)
		}
	}
	return struct {
		io.Reader
		io.Closer
	}{io.LimitReader(resp.Body, end-start+1), resp.Body}, nil
}

// contentRangeStart reads the first byte of a "bytes <start>-<end>/<size>" Content-Range.
func contentRangeStart(v string) (int64, bool) {
	rest, ok := strings.CutPrefix(v, "bytes ")
	if !ok {
		return 0, false
	}
	first, _, ok := strings.Cut(rest, "-")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(first), 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// get sends one ranged GET, trying again on 429, 5xx and connection failures.
func (u *HTTPUpstream) get(ctx context.Context, start, end int64) (*http.Response, error) {
	wait := u.Backoff
	var last error
	for attempt := 1; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.url, nil)
		if err != nil {
			return nil, fmt.Errorf("%w: bad link", ErrSourceUnreadable)
		}
		for k, vs := range u.headers {
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
		req.Header.Set("Accept-Encoding", "identity")

		resp, err := u.client.Do(req)
		var retryAfter time.Duration
		switch {
		case err != nil:
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// The error text names the URL: never keep it.
			last = fmt.Errorf("%w: the connection failed", ErrSourceUnreadable)
		case resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent:
			return resp, nil
		case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusGone:
			resp.Body.Close()
			return nil, fmt.Errorf("%w (HTTP %d)", ErrSourceExpired, resp.StatusCode)
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			retryAfter = parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
			resp.Body.Close()
			last = fmt.Errorf("%w (HTTP %d)", ErrSourceUnreadable, resp.StatusCode)
		default:
			resp.Body.Close()
			return nil, fmt.Errorf("%w (HTTP %d)", ErrSourceUnreadable, resp.StatusCode)
		}
		if attempt >= u.Attempts {
			return nil, last
		}
		d := wait
		if retryAfter > 0 {
			d = retryAfter
		}
		d = min(d, u.MaxWait)
		if err := u.sleep(ctx, d); err != nil {
			return nil, err
		}
		wait *= 2
	}
}

// parseRetryAfter reads a Retry-After header: seconds or an HTTP date. 0 when absent or bad.
func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}
