package cassette

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"seanime/internal/shared/logging"
	"seanime/internal/util"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	"github.com/samber/lo"
)

// PipelineKind distinguishes video from audio pipelines
type PipelineKind int

const (
	VideoKind PipelineKind = iota
	AudioKind
)

func (k PipelineKind) String() string {
	if k == VideoKind {
		return "video"
	}
	return "audio"
}

// head represents an ffmpeg process encoding segments
type head struct {
	segment int32              // Current segment (updated as ffmpeg writes segments).
	first   int32              // First segment of this head's work (its start).
	end     int32              // First segment NOT included in this head's work.
	cmd     *exec.Cmd          // The ffmpeg process.
	stdin   io.WriteCloser     // Used to gracefully quit ffmpeg via "q".
	cancel  context.CancelFunc // Cancels the head's soft-close goroutine.
}

// deletedHead marks a killed head's slot (a function, not a package variable: module rule).
func deletedHead() head { return head{segment: -1, end: -1} }

// Pipeline manages a single encode stream
type Pipeline struct {
	kind     PipelineKind
	label    string // e.g. "video (720p)" or "audio 0"
	session  *Session
	segments *SegmentTable
	velocity *VelocityEstimator

	// heads tracks all in-flight encoder processes.
	headsMu       sync.RWMutex
	heads         []head
	activeHeadsWg sync.WaitGroup

	// killCh is closed when a head is killed, which aborts every WaitFor in progress; the next
	// segment request makes a new one (killSignal). Guarded by headsMu: segment requests of the
	// same pipeline run at the same time.
	killCh chan struct{}

	// lastRequested is the segment the player asked for last: it and the next three are never
	// removed to stay within the disk caps.
	lastRequested atomic.Int32

	// pacedPrefetching is true while a paced prefetch's head is starting (pacing.go): one at a time.
	pacedPrefetching atomic.Bool

	// reuseKey names the pipeline's quality or audio track in the session's record of finished
	// segments (Session.completed), shared by every pipeline of that quality or track.
	reuseKey string

	// previousDone is closed once the pipeline of the same quality or audio track dropped before
	// this one was made has stopped, or once Settings.previousStopLimit has passed since this one
	// was made, whichever comes first (nil: there was none). It is one deadline for the whole
	// pipeline, not one per request: a player that retries with short timeouts gets the quality
	// back once it has passed. The wait only avoids running two encoders of the same quality at
	// once: the pipelines' files never share a name, so it is not needed for safety.
	previousDone chan struct{}
	// stopped is closed when Kill has returned (every ffmpeg reaped, unfinished files removed).
	stopped  chan struct{}
	stopOnce sync.Once

	settings *Settings
	governor *Governor
	logger   *zerolog.Logger

	ctx    context.Context
	cancel context.CancelFunc

	// buildArgs is the strategy function that produces the quality-specific
	// part of the ffmpeg command line.
	buildArgs func(segmentTimes string) []string

	// outPathFmt returns the output path pattern for a given encoder ID.
	outPathFmt func(encoderID int) string

	// inputArgs, when set (a converted session's), replace the hardware profile's decode flags
	// before -i; beforeStart runs before each ffmpeg starts (the conversion budget's check).
	inputArgs   []string
	beforeStart func(ctx context.Context) error
}

// PipelineConfig configures a new pipeline
type PipelineConfig struct {
	Kind      PipelineKind
	Label     string
	Session   *Session
	Settings  *Settings
	Governor  *Governor
	Logger    *zerolog.Logger
	BuildArgs func(segmentTimes string) []string
	// OutPathFmt must give names no other pipeline uses (the session puts a generation in them).
	OutPathFmt func(encoderID int) string
	// ReuseKey names the quality or audio track in the session's record of finished segments.
	ReuseKey string
	// Previous is the dropped pipeline of the same quality or audio track, if any.
	Previous *Pipeline
	// InputArgs, when not nil, are the decode options before -i instead of the hardware
	// profile's (a converted session: its encoder decides, per source).
	InputArgs []string
	// BeforeStart, when set, runs before each ffmpeg of the pipeline starts; an error stops it.
	BeforeStart func(ctx context.Context) error
}

// NewPipeline creates a pipeline and initializes its segment table
func NewPipeline(cfg PipelineConfig) *Pipeline {
	ctx, cancel := context.WithCancel(context.Background())

	// The table follows the keyframe index: sized from the keyframes known now and grown with
	// each new batch, in one step under the index's lock (Follow). Reading the count first and
	// listening after lost the keyframes that arrived in between, and the table stayed shorter
	// than the index: a head past its end panicked (#332). The index grows the table before it
	// lets anyone see the new keyframes, so the table is never shorter than a Length read.
	segments := NewSegmentTable(0)

	p := &Pipeline{
		kind:        cfg.Kind,
		label:       cfg.Label,
		session:     cfg.Session,
		segments:    segments,
		velocity:    NewVelocityEstimator(30 * time.Second),
		heads:       make([]head, 0, 4),
		killCh:      make(chan struct{}),
		reuseKey:    cfg.ReuseKey,
		stopped:     make(chan struct{}),
		settings:    cfg.Settings,
		governor:    cfg.Governor,
		logger:      cfg.Logger,
		ctx:         ctx,
		cancel:      cancel,
		buildArgs:   cfg.BuildArgs,
		outPathFmt:  cfg.OutPathFmt,
		inputArgs:   cfg.InputArgs,
		beforeStart: cfg.BeforeStart,
	}

	cfg.Session.Keyframes.Follow(func(keyframes []float64) {
		segments.Grow(len(keyframes))
	})

	if prev := cfg.Previous; prev != nil {
		p.previousDone = make(chan struct{})
		go p.watchPrevious(prev, p.settings.previousStopWait())
	}

	// Reuse the segments earlier pipelines of this quality or track finished.
	p.reuseFinishedSegments()

	return p
}

// reuseFinishedSegments marks ready the segments that earlier pipelines of this quality or
// track finished (ffmpeg listed them as complete), served from their files. A file on disk is
// not proof of that: a stopped ffmpeg leaves its last segment half-written (#255), and one whose
// stop never ends may still write it. Only the record of finished segments is trusted.
func (p *Pipeline) reuseFinishedSegments() {
	length := int32(p.segments.Len())
	reused := 0
	for seg, path := range p.session.finishedSegments(p.reuseKey) {
		if seg >= 0 && seg < length && p.segments.MarkReady(seg, -1, path) {
			reused++
		}
	}
	if reused > 0 {
		p.logger.Debug().Int("count", reused).Str("pipeline", p.label).
			Msg("cassette: reusing segments already encoded")
	}
}

// watchPrevious closes previousDone once prev has stopped or limit has passed (one deadline for
// the pipeline, set when it was made), or when this pipeline is stopped first.
func (p *Pipeline) watchPrevious(prev *Pipeline, limit time.Duration) {
	defer close(p.previousDone)
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-prev.stopped:
	case <-timer.C:
		p.logger.Warn().Str("pipeline", p.label).
			Msg("cassette: a stopped ffmpeg didn't exit, encoding without waiting for it")
	case <-p.ctx.Done():
	}
}

// waitPrevious waits until previousDone (the dropped pipeline of this quality or track stopped,
// or the pipeline's deadline passed), or until the request's ctx ends, whichever is first.
func (p *Pipeline) waitPrevious(ctx context.Context) error {
	if p.previousDone == nil {
		return nil
	}
	select {
	case <-p.previousDone:
		if p.ctx.Err() != nil {
			return fmt.Errorf("cassette: pipeline cancelled")
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("cassette: %s waiting for the previous encoder to stop: %w", p.label, context.Cause(ctx))
	}
}

// GetIndex generates an hls variant playlist for this pipeline's segments
func (p *Pipeline) GetIndex(token string) (string, error) {
	return GenerateVariantPlaylist(
		p.session.Keyframes,
		float64(p.session.Info.Duration),
		token,
	), nil
}

// GetSegment blocks until the requested segment is ready and returns the path
// to the .ts file on disk
func (p *Pipeline) GetSegment(ctx context.Context, seg int32) (string, error) {
	// Take the kill channel (a new one if a kill closed the last one, so that a previously-killed
	// pipeline can service new requests)
	kill := p.killSignal()

	// A segment the playlist never listed (a stale or made-up request) has no keyframe and no
	// place in the table: answer an error instead of panicking on it.
	if seg < 0 || seg >= int32(p.segments.Len()) {
		return "", fmt.Errorf("cassette: %s segment %d does not exist (yet)", p.label, seg)
	}

	// The request's wait (for the head to start and for the segment) is bounded: its client
	// may disconnect, and a stuck ffmpeg must not keep the request forever.
	waitCtx, waitCancel := context.WithTimeout(ctx, 30*time.Second)
	defer waitCancel()

	// Record for velocity tracking
	p.velocity.Record(seg)
	p.lastRequested.Store(seg)

	// if the user jumped far, kill all distant heads
	// immediately so we don't waste resources. The kill closes the channel this request took
	// (the requests waiting on the killed heads must stop waiting), so this request waits on the
	// new one instead: it is about to start the head it needs and must not fail with its own kill.
	if p.velocity.DetectSeek(50) {
		if fresh := p.killDistantHeads(seg); fresh != nil {
			kill = fresh
		}
	}

	if p.segments.IsReady(seg) {
		p.prefetch(seg)
		return p.segmentPath(seg), nil
	}

	// decide whether to spawn a new encoder
	p.headsMu.RLock()
	distance := p.minHeadDistance(seg)
	scheduled := p.isScheduled(seg)
	nearest := p.nearestHeadBehind(seg)
	p.headsMu.RUnlock()

	// todo: improve
	// A paced head (pacing.go) advances at 1.5 times playing speed: waiting for it to reach a
	// segment far ahead (a skipped opening) would take longer than a new head's burst.
	if distance > 60 || !scheduled || p.pacedTooFar(seg, nearest, distance) {
		if err := p.runHead(waitCtx, seg); err != nil {
			return "", err
		}
	}

	// Wait for the segment, allowing the client's request ctx to
	// abort the wait early if they disconnect

	if err := p.segments.WaitFor(waitCtx, seg, kill); err != nil {
		return "", fmt.Errorf("cassette: %s segment %d not ready: %w", p.label, seg, err)
	}

	p.prefetch(seg)
	return p.segmentPath(seg), nil
}

// killSignal returns the channel a head kill closes. Requests share it until a kill closes it;
// the first request after that makes a new one. Replacing it on every request (as before #254)
// raced with the requests reading it, and left the requests already waiting with a channel that
// no kill would close.
func (p *Pipeline) killSignal() <-chan struct{} {
	p.headsMu.Lock()
	defer p.headsMu.Unlock()
	select {
	case <-p.killCh:
		p.killCh = make(chan struct{})
	default:
	}
	return p.killCh
}

// segmentPath returns the path for a ready segment
func (p *Pipeline) segmentPath(seg int32) string {
	return filepath.ToSlash(p.segments.Path(seg))
}

// Stop signals all ffmpeg heads to stop and closes the pipeline context, without waiting: it
// returns the channel closed once every process has exited (reaped, unfinished files removed),
// so a caller stopping several pipelines signals them all first and a stuck one delays no other.
func (p *Pipeline) Stop() <-chan struct{} {
	p.cancel() // Cancel the global pipeline context
	p.headsMu.Lock()
	for i := range p.heads {
		p.killHeadLocked(i)
	}
	p.headsMu.Unlock()

	p.stopOnce.Do(func() {
		go func() {
			// Closed whatever happens: a caller waiting for the stop must not wait forever.
			defer close(p.stopped)
			defer util.RecoverInModule(panicModule)
			// wait until all reaper goroutines have finished, ensuring no ffmpeg process is
			// still lingering and locking files
			p.activeHeadsWg.Wait()
		}()
	})
	return p.stopped
}

// Kill stops the pipeline and waits for all its processes to exit (Stop, then wait).
func (p *Pipeline) Kill() {
	<-p.Stop()
}

// killHeadLocked terminates an encoder head. headsMu must be held (it also guards killCh, so
// the channel is closed once).
func (p *Pipeline) killHeadLocked(id int) {
	select {
	case <-p.killCh:
	default:
		close(p.killCh)
	}
	h := p.heads[id]
	if h.cancel != nil {
		h.cancel()
	}
	if h.segment == -1 {
		return
	}
	if h.cmd == nil {
		// Its ffmpeg is still starting: runHead sees the cancelled head and stops it. Free the
		// slot now, or the request that sought would take the range as covered and wait for a
		// head that never comes instead of starting its own.
		p.heads[id] = deletedHead()
		return
	}
	// use Kill to guarantee termination across platforms (os.Interrupt is
	// unsupported on Windows for os.Process.Signal)
	_ = h.cmd.Process.Kill()
	p.heads[id] = deletedHead()
}

// killDistantHeads kills distant heads on seek. When it killed any, it returns the new kill
// channel (made under the same lock, so a later kill closes it) for the request that sought,
// which waits on the head it starts next; it returns nil when nothing was killed.
func (p *Pipeline) killDistantHeads(target int32) <-chan struct{} {
	p.headsMu.Lock()
	defer p.headsMu.Unlock()
	killed := false
	for i, h := range p.heads {
		if h.segment == -1 {
			continue
		}
		if abs32(h.segment-target) > 50 {
			p.logger.Trace().Int("eid", i).Int32("at", h.segment).Int32("target", target).
				Msg("cassette: killing distant head after seek")
			p.killHeadLocked(i)
			killed = true
		}
	}
	if !killed {
		return nil
	}
	// devnote: don't recreate the pipeline context here because we only cancelled
	// individual heads, not the whole pipeline. The requests already waiting keep the closed
	// channel and stop waiting; the seeking request and the next ones share this new one.
	p.killCh = make(chan struct{})
	return p.killCh
}

// encoder head management

// isScheduled reports if any head covers seg
func (p *Pipeline) isScheduled(seg int32) bool {
	for _, h := range p.heads {
		if h.segment >= 0 && h.segment <= seg && seg < h.end {
			return true
		}
	}
	return false
}

// minHeadDistance returns distance to nearest head
func (p *Pipeline) minHeadDistance(seg int32) float64 {
	t := p.session.Keyframes.Get(seg)
	best := math.Inf(1)
	for _, h := range p.heads {
		if h.segment < 0 || seg >= h.end {
			continue
		}
		ht := p.session.Keyframes.Get(h.segment)
		if ht > t {
			continue
		}
		if d := t - ht; d < best {
			best = d
		}
	}
	return best
}

// nearestHeadBehind returns the segment of the nearest head at or before seg that covers it (-1:
// none). headsMu must be held.
func (p *Pipeline) nearestHeadBehind(seg int32) int32 {
	best := int32(-1)
	for _, h := range p.heads {
		if h.segment < 0 || seg >= h.end || h.segment > seg {
			continue
		}
		if h.segment > best {
			best = h.segment
		}
	}
	return best
}

// prefetch speculatively spawns an encoder by using VelocityEstimator
func (p *Pipeline) prefetch(current int32) {
	// Audio is cheap to encode on demand, skip prefetch
	if p.kind == AudioKind {
		return
	}

	lookAhead := p.velocity.LookAhead(5) // base 5 segments, scales up
	length := int32(p.segments.Len())

	p.headsMu.RLock()
	defer p.headsMu.RUnlock()

	if p.session.Remote {
		// A paced session (pacing.go) prefetches by its own rule.
		p.pacedPrefetchLocked(current, length)
		return
	}

	for i := current + 1; i <= min(current+lookAhead, length-1); i++ {
		if p.segments.IsReady(i) {
			continue
		}
		if d := p.minHeadDistance(i); d < 60+5*float64(i-current) {
			continue
		}
		go func(s int32) {
			// runHead frees what it took on its way out (head slot, governor slot, ffmpeg), so
			// a panic only ends this speculative head: the requests start their own.
			defer util.RecoverInModule(panicModule)
			_ = p.runHead(p.ctx, s)
		}(i)
		return // only one speculative head per request
	}
}

// runHead launches an ffmpeg process from [start, end).
// it acquires a slot from the governor. ctx bounds the wait for the previous encoder of this
// quality or track (the request's).
func (p *Pipeline) runHead(ctx context.Context, start int32) error {
	if err := p.waitPrevious(ctx); err != nil {
		return err
	}
	if p.beforeStart != nil {
		// Before the governor's slot: a wait for video memory must not hold one.
		if err := p.beforeStart(ctx); err != nil {
			return err
		}
	}

	length, isDone := p.session.Keyframes.Length()
	end := min(start+100, length)
	// keep a 2-segment padding when keyframes are still arriving so we
	// never reference a keyframe that hasn't been extracted yet.
	if !isDone {
		end -= 2
	}
	// Never past the table (it follows the index, so this only guards the invariant).
	end = min(end, int32(p.segments.Len()))
	// A playback session's head covers about three minutes at most (pacing.go).
	end = p.pacedEnd(start, end)

	// shrink range to stop at the first already-ready segment.
	for i := start; i < end; i++ {
		if p.segments.IsReady(i) {
			end = i
			break
		}
	}
	if start >= end {
		return nil
	}

	// acquire a slot from the governor. The wait ends with the request (ctx: its client left, or
	// its deadline passed) or with the pipeline: with every slot taken (a stuck ffmpeg holds one),
	// waiting on the pipeline alone kept the request past its deadline, without end.
	acquireCtx, cancelAcquire := context.WithCancel(ctx)
	stopAcquireOnStop := context.AfterFunc(p.ctx, cancelAcquire)
	release, err := p.governor.Acquire(acquireCtx)
	stopAcquireOnStop()
	cancelAcquire()
	if err != nil {
		return fmt.Errorf("cassette: governor denied slot: %w", err)
	}
	// guard against the select race: when both the semaphore and ctx.Done()
	// are immediately ready, Go picks randomly. If the semaphore won but the
	// context was already cancelled (e.g. pipeline was Kill()ed), bail now.
	if p.ctx.Err() != nil {
		release()
		return fmt.Errorf("cassette: pipeline cancelled")
	}

	headCtx, headCancel := context.WithCancel(p.ctx)

	// The head counts in activeHeadsWg from now on, before its ffmpeg starts: Stop's channel
	// (closed once activeHeadsWg is done) must not close while an ffmpeg started here, but not
	// registered yet, is still running. It used to be counted only at registration, so a stop
	// in between said the pipeline had stopped while that ffmpeg still ran and held its governor
	// slot. Added under headsMu and only while the pipeline isn't stopped: Stop cancels the
	// context, then takes headsMu, then waits, so the Add never races with the Wait.
	p.headsMu.Lock()
	if p.ctx.Err() != nil {
		p.headsMu.Unlock()
		headCancel()
		release()
		return fmt.Errorf("cassette: pipeline cancelled")
	}
	p.activeHeadsWg.Add(1)
	encoderID := len(p.heads)
	p.heads = append(p.heads, head{segment: start, first: start, end: end, cancel: headCancel})
	p.headsMu.Unlock()
	// Until its ffmpeg is registered, any way out (a panic too) frees the head's slot: a slot
	// left as {segment, end, cmd: nil} looks like an encoder working on that range, so requests
	// for those segments would never start one again (they would wait 30 s and fail). It also
	// stops an ffmpeg started but not registered, and gives the governor slot back. Once
	// registered, the reaper (reapProcess) does all this and marks the head done in activeHeadsWg.
	registered := false
	var started *exec.Cmd // an ffmpeg started and not reaped yet
	defer func() {
		if !registered {
			if started != nil {
				_ = started.Process.Kill()
				_ = started.Wait()
				first := start // the pre-segment too (startSeg, below)
				if first != 0 {
					first--
				}
				p.removeUnfinishedSegments(encoderID, first, end)
			}
			p.headsMu.Lock()
			p.heads[encoderID] = deletedHead()
			p.headsMu.Unlock()
			headCancel()
			release()
			p.activeHeadsWg.Done()
		}
	}()

	if hook := p.settings.hooks.headStarting; hook != nil {
		hook(start)
	}

	// build ffmpeg arguments
	startSeg := start
	startRef := float64(0)
	if start != 0 {
		startSeg = start - 1
		if p.kind == AudioKind {
			// audio needs pre-context to avoid ~100ms of silence at segment
			// boundaries
			startRef = p.session.Keyframes.Get(startSeg)
		} else {
			// video: nudge seek point past the keyframe to prevent ffmpeg from
			// accidentally landing on the prior keyframe
			if startSeg+1 == length {
				startRef = (p.session.Keyframes.Get(startSeg) + float64(p.session.Info.Duration)) / 2
			} else {
				startRef = (p.session.Keyframes.Get(startSeg) + p.session.Keyframes.Get(startSeg+1)) / 2
			}
		}
	}

	endPad := int32(1)
	if end == length {
		endPad = 0
	}

	// We must include the "start" keyframe as a boundary so ffmpeg spits out
	// the pre-segment (which we discard) as a separate file
	firstBoundary := start + 1
	if start != 0 {
		firstBoundary = start
	}

	segmentTimes := p.session.Keyframes.Slice(firstBoundary, end+endPad)
	if len(segmentTimes) == 0 {
		segmentTimes = []float64{9_999_999}
	}

	outPath := p.outPathFmt(encoderID)
	if err := os.MkdirAll(filepath.Dir(outPath), 0755); err != nil {
		return err
	}

	args := []string{"-nostats", "-hide_banner", "-loglevel", "warning"}
	if p.inputArgs != nil {
		args = append(args, p.inputArgs...)
	} else {
		args = append(args, p.settings.HwAccel.DecodeFlags...)
	}

	if startRef != 0 {
		if p.kind == VideoKind {
			// -noaccurate_seek gives faster seeks for video and is required
			// for correct segment boundary behaviour in transmux mode
			args = append(args, "-noaccurate_seek")
		}
		args = append(args, "-ss", fmt.Sprintf("%.6f", startRef))
	}

	if end+1 < length {
		endRef := p.session.Keyframes.Get(end + 1)
		// compensate for the offset between the requested -ss and the actual
		// keyframe that ffmpeg landed on
		endRef += startRef - p.session.Keyframes.Get(startSeg)
		args = append(args, "-to", fmt.Sprintf("%.6f", endRef))
	}

	args = append(args, "-sn", "-dn")
	args = append(args, remoteInputArgs(p.session.Remote)...)
	args = append(args, pacedInputArgs(p.session.Remote)...)
	args = append(args,
		"-i", p.session.Input,
		"-map_metadata", "-1", // ?
		"-map_chapters", "-1", // ?
		"-start_at_zero",
		"-copyts",
		"-muxdelay", "0",
	)

	segStr := toSegmentStr(segmentTimes)
	args = append(args, p.buildArgs(segStr)...)

	// Compute segment_times relative to -ss start.
	relTimes := lo.Map(segmentTimes, func(t float64, _ int) float64 {
		return t - p.session.Keyframes.Get(startSeg)
	})

	args = append(args,
		"-f", "segment",
		"-segment_time_delta", "0.05",
		"-segment_format", "mpegts",
		"-segment_times", toSegmentStr(relTimes),
		"-segment_list_type", "flat",
		"-segment_list", "pipe:1",
		"-segment_start_number", fmt.Sprint(startSeg),
		outPath,
	)

	p.logger.Trace().Str("pipeline", p.label).Int("eid", encoderID).
		Int32("start", start).Int32("end", end).
		Msgf("cassette: spawning ffmpeg")

	cmd := util.NewCmdCtx(context.Background(), p.settings.FfmpegPath, args...)
	cmd.Env = loopbackEnv(p.session.Input) // the loopback URL's secret never goes through a proxy

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	// A child of a killed ffmpeg that still holds its output must not keep Wait (and so Kill and
	// the next pipeline of this quality or track) waiting.
	cmd.WaitDelay = p.settings.waitDelay()

	if err := cmd.Start(); err != nil {
		return err
	}
	started = cmd

	// Register the process under headsMu, and only while the pipeline isn't stopped: Stop cancels
	// the context, then takes headsMu to kill the heads, then waits on activeHeadsWg. A head
	// registered first is killed by Stop; one that comes after sees the cancelled context and
	// stops itself. Either way Stop's wait lasts until the process is reaped (the head was
	// counted in activeHeadsWg before ffmpeg started).
	p.headsMu.Lock()
	if p.ctx.Err() != nil || headCtx.Err() != nil { // stopped, or this head cancelled (a seek) meanwhile
		p.heads[encoderID] = deletedHead() // free the slot now (the deferred cleanup does it too)
		p.headsMu.Unlock()
		return fmt.Errorf("cassette: pipeline cancelled") // the deferred cleanup stops ffmpeg
	}
	registered = true
	started = nil
	p.heads[encoderID].cmd = cmd
	p.heads[encoderID].stdin = stdin
	p.headsMu.Unlock()

	// read segment list from stdout
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		// A panic stops this head (ffmpeg is killed, the reaper frees the rest) and wakes the
		// requests waiting for its segments: they fail now instead of after 30 s, and the next one
		// starts a new head.
		defer util.HandlePanicInModuleThen(panicModule, func() {
			p.headsMu.Lock()
			if p.heads[encoderID].segment != -1 {
				p.killHeadLocked(encoderID)
			}
			p.headsMu.Unlock()
		})
		p.readSegments(headCtx, encoderID, start, end, length, stdout, stdin)
	}()

	// cancel listener, propagates context cancellation to ffmpeg
	go func(ctx context.Context) {
		defer util.RecoverInModule(panicModule)
		<-ctx.Done()
		_, _ = stdin.Write([]byte("q"))
		_ = stdin.Close()
	}(headCtx)

	// Goroutine: reap process and release governor slot.
	go p.reapProcess(encoderID, startSeg, end, cmd, readDone, &stderr, release, headCancel)

	return nil
}

// readSegments processes the segment list from stdout.
// As each segment is ready, it marks it as ready in the segments map.
func (p *Pipeline) readSegments(
	headCtx context.Context,
	encoderID int,
	start, end, length int32,
	stdout io.ReadCloser,
	stdin io.WriteCloser,
) {
	scanner := bufio.NewScanner(stdout)
	format := filepath.Base(p.outPathFmt(encoderID))

	for scanner.Scan() {
		runHook(p.settings.hooks.segmentListed)
		var seg int32
		if _, err := fmt.Sscanf(scanner.Text(), format, &seg); err != nil {
			continue
		}
		if seg < start {
			continue // pre-segment produced by -ss padding, discard
		}
		if headCtx.Err() != nil {
			// The head was told to quit (a seek far away, the pipeline stopped): ffmpeg got "q"
			// and closes the segment it is writing early, then lists it like a complete one.
			// Nothing listed from now on can be trusted.
			return
		}

		p.headsMu.Lock()
		p.heads[encoderID].segment = seg
		p.headsMu.Unlock()

		if p.segments.IsReady(seg) {
			// another encoder beat us, quit to avoid duplicate work
			_, _ = stdin.Write([]byte("q"))
			_ = stdin.Close()
			return
		}

		// ffmpeg lists a segment once it is complete: from now on any pipeline of this quality
		// or track may serve it.
		// (Only when this head marked it: a segment another head marked first is served from that
		// head's file, and this one's is removed by the reaper.)
		path := fmt.Sprintf(p.outPathFmt(encoderID), seg)
		if p.segments.MarkReady(seg, encoderID, path) {
			p.session.recordFinishedSegment(p.reuseKey, seg, path)
			if disk := p.settings.disk; disk != nil {
				disk.add(p, seg, path)
			}
		}

		if seg == end-1 {
			return // range complete, ffmpeg will finish naturally
		}
		if p.segments.IsReady(seg + 1) {
			// next segment already done by another head, no point continuing
			_, _ = stdin.Write([]byte("q"))
			_ = stdin.Close()
			return
		}
	}
}

// reapProcess waits for the ffmpeg process to exit, removes the segment files
// it did not finish, marks its head as deleted, and releases the governor slot.
// If a hardware acceleration failure is detected, it logs actionable guidance.
func (p *Pipeline) reapProcess(
	encoderID int,
	firstSeg, lastSeg int32,
	cmd *exec.Cmd,
	readDone <-chan struct{},
	stderr *strings.Builder,
	release func(),
	headCancel context.CancelFunc,
) {
	defer p.activeHeadsWg.Done() // Signal that this head has completely exited
	defer release()              // Always release the governor slot
	defer headCancel()           // Cancel the head context to free the soft-close goroutine
	// A panic still reaps ffmpeg and frees the head's slot (the defers above do the rest), so a
	// stop waiting for the pipeline ends and requests for the head's range start a new one.
	waited := false
	defer util.HandlePanicInModuleThen(panicModule, func() {
		if !waited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			<-readDone // Wait closed stdout: the reader returns
			p.removeUnfinishedSegments(encoderID, firstSeg, lastSeg)
		}
		p.headsMu.Lock()
		if p.heads[encoderID].segment != -1 {
			p.killHeadLocked(encoderID) // wakes the requests waiting for its segments
		}
		p.headsMu.Unlock()
	})
	runHook(p.settings.hooks.reap)

	err := cmd.Wait()
	waited = true
	// Wait closed stdout, so the segment list reader returns; after it no segment of this head
	// is marked ready any more.
	<-readDone
	p.removeUnfinishedSegments(encoderID, firstSeg, lastSeg)

	// Check for hardware acceleration failures in stderr
	if len(p.settings.HwAccel.DecodeFlags) > 0 && DetectHwAccelFailure(stderr.String()) {
		p.logger.Warn().Int("eid", encoderID).
			Str("hwaccel", FormatHwAccelSummary(p.settings.HwAccel)).
			Msg("cassette: hardware acceleration failed, consider switching to CPU or a different backend")
	}

	var exitErr *exec.ExitError
	switch {
	case errors.As(err, &exitErr) && exitErr.ExitCode() == 255:
		p.logger.Trace().Int("eid", encoderID).Msg("cassette: ffmpeg process terminated")
	case err != nil && strings.Contains(err.Error(), "killed"):
		p.logger.Trace().Int("eid", encoderID).Msg("cassette: ffmpeg process killed intentionally")
	case err != nil:
		p.logger.Error().Int("eid", encoderID).
			Err(fmt.Errorf("%s: %s", err, logging.RedactText(stderr.String()))). // ffmpeg names its input: a URL with a secret for a remote source
			Msg("cassette: ffmpeg process failed")
	default:
		p.logger.Trace().Int("eid", encoderID).Str("pipeline", p.label).
			Msg("cassette: ffmpeg process exited cleanly")
	}

	p.headsMu.Lock()
	p.heads[encoderID] = deletedHead()
	p.headsMu.Unlock()
	// The segment this ffmpeg was at couldn't be removed while it ran (a request counted on it):
	// now that it exited, the caps are checked again, or a session could stay over them until its
	// next segment is listed.
	if disk := p.settings.disk; disk != nil {
		disk.enforce(p.session)
	}
}

// removeUnfinishedSegments deletes the files of segments [firstSeg, lastSeg] that this head
// wrote but did not finish, once its ffmpeg has exited: the segment it was writing when it was
// killed or told to quit (ffmpeg writes straight to the final name), the pre-segment, and the
// segments another head finished first. They are never reused (only finished segments are, see
// reuseFinishedSegments); this only frees the disk. The names are this head's own (its pipeline's
// generation and its encoder number), so no other pipeline's file is touched, however late the
// stop ends. Removing after the exit also works on Windows, where an open file can't be deleted.
func (p *Pipeline) removeUnfinishedSegments(encoderID int, firstSeg, lastSeg int32) {
	outPath := p.outPathFmt(encoderID)
	for seg := firstSeg; seg <= lastSeg; seg++ {
		if seg < int32(p.segments.Len()) && p.segments.IsReady(seg) && p.segments.EncoderID(seg) == encoderID {
			continue // finished by this head: it is served from this file
		}
		if err := os.Remove(fmt.Sprintf(outPath, seg)); err == nil {
			p.logger.Trace().Int("eid", encoderID).Int32("segment", seg).Str("pipeline", p.label).
				Msg("cassette: removed a segment ffmpeg did not finish")
		}
	}
}

// helpers

func toSegmentStr(times []float64) string {
	parts := make([]string, len(times))
	for i, t := range times {
		parts[i] = fmt.Sprintf("%.6f", t)
	}
	return strings.Join(parts, ",")
}
