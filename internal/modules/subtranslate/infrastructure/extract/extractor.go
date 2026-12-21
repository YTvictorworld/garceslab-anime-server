// Package extract reads the events of one text subtitle track from a remote Matroska (MKV)
// file over HTTP Range requests, without downloading the file. It is the server-side port of
// the TV's subtitle extractor.
//
// Strategy:
//
//   - Header: one Range read of the first 2 MiB gives the EBML header, the Segment, the
//     SeekHead, Info, Tracks and usually Chapters; elements the SeekHead places further away
//     are read with their own small reads.
//   - "cues": the Cues index (position from the SeekHead) lists, for every subtitle block,
//     its cluster and its position inside the cluster. Only the cluster header (for the
//     cluster timestamp) and the block itself are read. Nearby byte ranges are merged into one
//     read (MergeGap, MaxRead). With a focus time the blocks around it come first (the part
//     someone is watching), then the rest from the beginning, never emitting a block twice.
//   - "scan" (optional fallback when the track has no cue points): the clusters are read
//     sequentially from the first one, in MaxRead chunks, under a bandwidth cap, skipping the
//     bytes of large blocks of other tracks.
//
// The same IP streams video to the TVs, so the extractor is polite to the CDN: one request at a
// time, at least MinInterval between request starts, Retry-After and exponential backoff on
// 429/503 and network errors, a fresh link on 403/410. URLs and subtitle text are never logged
// nor put in errors (debrid links are secrets).
package extract

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/rs/zerolog"
)

// Errors.
var (
	// ErrNoCues: the track has no cue points and the scan fallback is not allowed.
	ErrNoCues = errors.New("extract: the subtitle track has no cue points")
	// ErrNoRange: the server ignores Range requests (it answered 200 with the whole file).
	ErrNoRange = errors.New("extract: the server does not support range requests")
	// ErrNotMatroska: the file does not start with an EBML header and a Segment.
	ErrNotMatroska = errors.New("extract: not a Matroska file")
	// ErrCorrupt: the file has an invalid or truncated element where one was expected.
	ErrCorrupt = errors.New("extract: corrupt Matroska data")
	// ErrTrackNotFound: the header has no subtitle track with that number.
	ErrTrackNotFound = errors.New("extract: subtitle track not found")
	// ErrUnsupportedCodec: the track is not a text subtitle track (ASS, SSA, SRT, WebVTT).
	ErrUnsupportedCodec = errors.New("extract: unsupported subtitle codec")
	// ErrUnsupportedEncoding: the track is encrypted or compressed with bzlib/lzo.
	ErrUnsupportedEncoding = errors.New("extract: unsupported track content encoding")
	// ErrLinkRejected: the server kept answering 403/410 after fresh links.
	ErrLinkRejected = errors.New("extract: the server rejected the link")
	// ErrHTTPStatus: the server answered an unexpected status.
	ErrHTTPStatus = errors.New("extract: unexpected HTTP status")
)

// Defaults of Options.
const (
	DefaultMinInterval     = time.Second
	DefaultMergeGap        = 256 << 10
	DefaultMaxRead         = 4 << 20
	DefaultMaxBackoff      = 5 * time.Minute
	DefaultScanBytesPerSec = 8 << 20

	// firstBackoff is the first wait after a 429/503/network error without Retry-After.
	firstBackoff = 10 * time.Second
	// maxRetryAfter caps a server's Retry-After (a broken server could ask for days).
	maxRetryAfter = 30 * time.Minute
	// maxLinkRefreshes is how many fresh links one read asks for on 403/410.
	maxLinkRefreshes = 3
)

// Link opens a fresh direct link for the file (debrid links expire). release is called when
// the link is no longer used.
type Link func(ctx context.Context) (url string, release func(), err error)

// Clock is the time source; tests use a fake one that advances instantly.
type Clock interface {
	Now() time.Time
	// Sleep waits d or until ctx is done (then it returns ctx.Err()).
	Sleep(ctx context.Context, d time.Duration) error
}

// Options configure an Extractor. Zero values mean the defaults.
type Options struct {
	HTTPClient  *http.Client  // nil = a client with sane timeouts
	Clock       Clock         // nil = real clock
	MinInterval time.Duration // min time between two request starts (default 1s)
	MergeGap    int64         // merge byte ranges closer than this (default 256 KiB)
	MaxRead     int64         // max bytes of one read (default 4 MiB)
	MaxBackoff  time.Duration // cap of the exponential backoff (default 5 min; it starts at 10 s)
	// AllowScan allows the sequential "scan" fallback when the track has no cue points.
	AllowScan       bool
	ScanBytesPerSec int64           // bandwidth cap of the scan (default 8 MiB/s)
	Logger          *zerolog.Logger // never gets URLs or subtitle text
}

// Extractor extracts subtitle events from remote Matroska files. It is safe for concurrent
// use; each call paces its own requests.
type Extractor struct {
	client      *http.Client
	clock       Clock
	minInterval time.Duration
	mergeGap    int64
	maxRead     int64
	maxBackoff  time.Duration
	allowScan   bool
	scanRate    int64
	log         zerolog.Logger
}

// New builds an Extractor, filling the defaults.
func New(opts Options) *Extractor {
	x := &Extractor{
		client:      opts.HTTPClient,
		clock:       opts.Clock,
		minInterval: opts.MinInterval,
		mergeGap:    opts.MergeGap,
		maxRead:     opts.MaxRead,
		maxBackoff:  opts.MaxBackoff,
		allowScan:   opts.AllowScan,
		scanRate:    opts.ScanBytesPerSec,
		log:         zerolog.Nop(),
	}
	if x.client == nil {
		x.client = defaultClient()
	}
	if x.clock == nil {
		x.clock = realClock{}
	}
	if x.minInterval <= 0 {
		x.minInterval = DefaultMinInterval
	}
	if x.mergeGap <= 0 {
		x.mergeGap = DefaultMergeGap
	}
	if x.maxRead <= 0 {
		x.maxRead = DefaultMaxRead
	}
	if x.maxRead < 64<<10 {
		x.maxRead = 64 << 10
	}
	if x.maxBackoff <= 0 {
		x.maxBackoff = DefaultMaxBackoff
	}
	if x.scanRate <= 0 {
		x.scanRate = DefaultScanBytesPerSec
	}
	if opts.Logger != nil {
		x.log = opts.Logger.With().Str("component", "subtranslate-extract").Logger()
	}
	return x
}

// defaultClient has connect/header timeouts and an overall limit far above one MaxRead read.
func defaultClient() *http.Client {
	return &http.Client{
		Timeout: 3 * time.Minute,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			MaxIdleConnsPerHost:   2,
			ForceAttemptHTTP2:     true,
		},
	}
}

// realClock is the wall clock.
type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) Sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
