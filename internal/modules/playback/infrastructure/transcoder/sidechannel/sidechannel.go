// Package sidechannel keeps a file's subtitles coming while the server repackages or converts
// its video (plan #100, §3.5 point 5, step 9).
//
// A repackaged or converted stream reaches the player as HLS segments, which carry no subtitles:
// the player draws them itself (ASS with JASSUB, PGS on a canvas, text with media-captions), from
// the same "subtitle-event" messages a direct stream sends. The side channel reads the
// subtitle tracks of the session's own file with the server's Matroska parser and sends those
// messages, so the events are the source's, whatever happens to the video.
//
// It reads the file through a reader the caller opens on the session's source (the loopback
// source's cache, so the bytes ffmpeg already downloaded are not fetched again), not from
// ffmpeg's output: the converter runs one ffmpeg per range of segments, stops and restarts them
// on a seek and serves segments it made before without running one, so its output would leave
// gaps exactly where the player seeks back to.
//
// Each Seek starts a new generation: the player clears its subtitles for a newer generation, so
// every event from the new position on is sent again, even one sent before; within a generation
// an event is sent once (keyed by mkvparser.GetSubtitleEventKey). A newer Seek stops the older
// reader, and nothing of an older generation is sent after a newer one began.
package sidechannel

import (
	"context"
	"crypto/sha256"
	"io"
	"math"
	"sync"
	"sync/atomic"
	"time"

	matroska "seanime/internal/modules/playback/contracts/matroska"
	mkvparser "seanime/internal/modules/playback/infrastructure/matroska"
	"seanime/internal/util"

	"github.com/rs/zerolog"
)

// Sink receives the subtitle events, as the native player sends them to a client
// (nativeplayer.NativePlayer.SubtitleEventsWithGen).
type Sink interface {
	SubtitleEventsWithGen(clientId string, events []*matroska.SubtitleEvent, playbackID string, gen int64, seekTime float64)
}

// Options configure a side channel.
type Options struct {
	// ClientID and PlaybackID address the messages: the player keeps only its own playback's.
	ClientID   string
	PlaybackID string
	// Parser is the session's file parser (its metadata already read for the decision).
	Parser matroska.Parser
	// Open returns a new reader of the session's file; the channel closes it.
	Open func() (io.ReadSeekCloser, error)
	Sink Sink
	// FileSize is the file's length, for the start of a file without Cues (0: start at 0).
	FileSize int64
	Logger   *zerolog.Logger

	// Generations numbers the channel's generations (nil: its own counter, from 1). The player
	// drops a batch whose generation is lower than the last it saw for the same playback id, so
	// every channel that sends for one playback id must share one counter: a channel made again
	// for the same playback (the session reopened on another audio track) goes on from there.
	Generations *atomic.Int64

	// FlushInterval and MaxBatch shape the messages (defaults 100 ms and 200 events): events
	// are sent in batches, the first one of a generation at once.
	FlushInterval time.Duration
	MaxBatch      int
}

// Channel sends a session's subtitle events from the position the player is at.
type Channel struct {
	opts Options

	mu         sync.Mutex
	generation int64
	cancel     context.CancelFunc // the current generation's reader
	done       chan struct{}      // closed when the current generation's reader stopped
	closed     bool
	// sent holds the events sent in the current generation (hashes of their keys: a PGS event's
	// key holds its whole image).
	sent map[[sha256.Size]byte]struct{}
}

// New makes a side channel. Nothing is read until the first Seek.
func New(opts Options) *Channel {
	if opts.FlushInterval <= 0 {
		opts.FlushInterval = 100 * time.Millisecond
	}
	if opts.MaxBatch <= 0 {
		opts.MaxBatch = 200
	}
	if opts.Logger == nil {
		opts.Logger = new(zerolog.Nop())
	}
	if opts.Generations == nil {
		opts.Generations = new(atomic.Int64)
	}
	return &Channel{opts: opts}
}

// Seek starts sending the events from seconds on (0: the start), as a new generation, and returns
// it. The previous generation's reader is stopped first.
func (c *Channel) Seek(seconds float64) int64 {
	seconds = max(seconds, 0)
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		seconds = 0
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return 0
	}
	if c.cancel != nil {
		c.cancel()
	}
	gen := c.opts.Generations.Add(1)
	c.generation = gen
	c.sent = map[[sha256.Size]byte]struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	c.cancel, c.done = cancel, done
	c.mu.Unlock()

	go func() {
		defer close(done)
		defer cancel()
		// A panic on a crafted file ends this generation's subtitles, not the server.
		defer util.RecoverInModule("sidechannel")
		c.run(ctx, gen, seconds)
	}()
	return gen
}

// Close stops the channel and waits for its reader to stop. Seek does nothing afterwards.
func (c *Channel) Close() {
	c.mu.Lock()
	c.closed = true
	cancel, done := c.cancel, c.done
	c.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// run reads the file from the cluster before seconds and sends the events of generation gen.
func (c *Channel) run(ctx context.Context, gen int64, seconds float64) {
	logger := c.opts.Logger
	metadata := c.opts.Parser.GetMetadata(ctx)
	if metadata == nil || metadata.Error != nil || len(metadata.SubtitleTracks) == 0 {
		return
	}
	reader, err := c.opts.Open()
	if err != nil {
		logger.Warn().Err(err).Msg("sidechannel: couldn't open the file for its subtitles")
		return
	}
	// Closed when the generation ends (a newer Seek, Close) too, so a read waiting on the network
	// (the parser's search for a cluster runs before it watches ctx) ends with it.
	var closeOnce sync.Once
	closeReader := func() { closeOnce.Do(func() { _ = reader.Close() }) }
	defer closeReader()
	stop := context.AfterFunc(ctx, closeReader)
	defer stop()

	offset, backoff := StartOffset(metadata, c.opts.FileSize, seconds)
	events, errs, _ := c.opts.Parser.ExtractSubtitles(ctx, reader, offset, backoff, seconds)

	ticker := time.NewTicker(c.opts.FlushInterval)
	defer ticker.Stop()
	batch := make([]*matroska.SubtitleEvent, 0, c.opts.MaxBatch)
	first := true
	flush := func() bool {
		if len(batch) == 0 {
			return true
		}
		ok := c.send(gen, batch, seconds)
		batch = batch[:0]
		first = false
		return ok
	}
	for events != nil || errs != nil {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !flush() {
				return
			}
		case ev, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			if ev == nil {
				continue
			}
			batch = append(batch, ev)
			if first || len(batch) >= c.opts.MaxBatch {
				if !flush() {
					return
				}
			}
		case err, ok := <-errs:
			if !ok {
				errs = nil
				continue
			}
			if err != nil {
				logger.Warn().Err(err).Int64("generation", gen).Msg("sidechannel: reading the subtitles stopped")
			}
			errs = nil
		}
	}
	flush()
}

// send hands the events of generation gen not sent yet in it to the sink. It reports false when
// gen is no longer the current generation (nothing is sent then).
func (c *Channel) send(gen int64, events []*matroska.SubtitleEvent, seekTime float64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.generation || c.closed {
		return false
	}
	out := make([]*matroska.SubtitleEvent, 0, len(events))
	for _, ev := range events {
		key := sha256.Sum256([]byte(mkvparser.GetSubtitleEventKey(ev)))
		if _, ok := c.sent[key]; ok {
			continue
		}
		c.sent[key] = struct{}{}
		out = append(out, ev)
	}
	if len(out) > 0 {
		// Under the lock, so a newer Seek can't start sending before this older batch is out.
		c.opts.Sink.SubtitleEventsWithGen(c.opts.ClientID, out, c.opts.PlaybackID, gen, seekTime)
	}
	return true
}

// Preroll is how far before the seek position the reading starts, so the events already on
// screen there are sent too: 10 s for text tracks, 30 s when the file has an image track (a PGS
// subtitle's end is only known from the next display set). The direct stream uses the same.
func Preroll(metadata *matroska.Metadata) float64 {
	for _, track := range metadata.SubtitleTracks {
		if track.CodecID == "S_HDMV/PGS" {
			return 30
		}
	}
	return 10
}

// backoffWithoutCues is how far before a guessed offset the reading starts in a file without
// Cues (the parser then looks for the next cluster from there).
const backoffWithoutCues int64 = 1 << 20

// StartOffset is where the reading starts for a seek to seconds: the cluster of the last cue at or
// before seconds minus the preroll (exact, no backoff), or, in a file without Cues, the
// proportional position minus a backoff. It returns 0 for the start.
func StartOffset(metadata *matroska.Metadata, fileSize int64, seconds float64) (offset, backoff int64) {
	if seconds <= 0 {
		return 0, 0
	}
	if len(metadata.Cues) > 0 {
		// The latest cue at or before the target, whatever the order the file lists them in.
		target := uint64(max(seconds-Preroll(metadata), 0) * 1e9)
		var best *matroska.CueInfo
		for _, cue := range metadata.Cues {
			if cue != nil && cue.Time <= target && (best == nil || cue.Time > best.Time) {
				best = cue
			}
		}
		if best == nil {
			return 0, 0
		}
		return int64(best.Position), 0
	}
	if fileSize <= 0 || metadata.Duration <= 0 {
		return 0, 0
	}
	progress := min(max((seconds-Preroll(metadata))/metadata.Duration, 0), 1)
	offset = min(int64(progress*float64(fileSize)), max(fileSize-backoffWithoutCues, 0))
	if offset <= 0 {
		return 0, 0
	}
	return offset, backoffWithoutCues
}
