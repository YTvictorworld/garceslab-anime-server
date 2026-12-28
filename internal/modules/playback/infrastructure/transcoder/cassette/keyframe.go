package cassette

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/modules/playback/infrastructure/transcoder/videofile"
	"seanime/internal/shared/logging"
	"seanime/internal/util"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

// keyframeStallTimeout is how long ffprobe may print nothing before the keyframe extraction gives
// up (a network drive that stopped answering mid-read). ffprobe prints a line per video packet, so
// a working one is never silent this long; a slow but working read of a big file is not cut short.
const keyframeStallTimeout = 2 * time.Minute

// errFfprobeStalled is the cause given when ffprobe printed nothing for the stall timeout.
var errFfprobeStalled = errors.New("ffprobe stopped answering (is the file on a drive that stopped responding?)")

// keyframeEndTolerance is how far before the end of the file the last keyframe may be when ffprobe
// reported an error: more is a read cut short (a cut-off file, a read error), not the last group
// of pictures. It is generous, since an error alone (a damaged frame) doesn't make a read short.
const keyframeEndTolerance = 30.0 // seconds

// errReadCutShort is returned (wrapped) by extractKeyframes when ffprobe stopped well before the
// end of the file without failing: the keyframes read are served and marked done, as before (the
// file plays as far as it goes), but the index is never saved. It stays in the cache (memory
// only) until the file changes (an unfinished download that went on): then it is read again.
var errReadCutShort = errors.New("ffprobe stopped before the end of the file")

// KeyframeIndex holds extracted keyframe timestamps
type KeyframeIndex struct {
	Sha       string    `json:"sha"`
	Keyframes []float64 `json:"keyframes"`
	IsDone    bool      `json:"isDone"`

	mu        sync.RWMutex
	ready     sync.WaitGroup
	readyOnce sync.Once
	// err is why the first keyframes could not be read (set once, before ready is released).
	err error
	// failed is why the extraction stopped after the first keyframes (guarded by mu): the index is
	// incomplete for good, so its session must not serve an open playlist that never ends.
	failed    error
	listeners []func(keyframes []float64)

	// readStamp is the file's size and modification time when the extraction started, and
	// cutShort whether ffprobe stopped well before its end (both guarded by mu). A cut-short
	// index is kept in memory only, and read again once the file changed (changedSinceCutShort).
	readStamp fileStamp
	cutShort  bool

	// afterLength runs at the end of Length, outside the lock (a seam for tests, set under mu; nil
	// in production): keyframes that arrive right after a caller read how many there were.
	afterLength func()
}

// fileStamp is what tells whether a file changed: its size and modification time (ok is false
// when it could not be read, which also counts as a state to compare).
type fileStamp struct {
	ok    bool
	size  int64
	mtime int64
}

func stampOf(path string) fileStamp {
	fi, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{ok: true, size: fi.Size(), mtime: fi.ModTime().UnixNano()}
}

func (ki *KeyframeIndex) setReadStamp(st fileStamp) {
	ki.mu.Lock()
	defer ki.mu.Unlock()
	ki.readStamp = st
}

// changedSinceCutShort reports whether this is a cut-short index of a file that changed since it
// was read (a download that went on): it must be read again. A complete index never is.
func (ki *KeyframeIndex) changedSinceCutShort(path string) bool {
	ki.mu.RLock()
	cutShort, st := ki.cutShort, ki.readStamp
	ki.mu.RUnlock()
	return cutShort && stampOf(path) != st
}

// fail records that the extraction stopped after the first keyframes were released.
func (ki *KeyframeIndex) fail(err error) {
	ki.mu.Lock()
	defer ki.mu.Unlock()
	ki.failed = err
	// No keyframe comes any more (as in markDone).
	ki.listeners = nil
}

// failure returns why the extraction stopped after the first keyframes (nil if it didn't).
func (ki *KeyframeIndex) failure() error {
	ki.mu.RLock()
	defer ki.mu.RUnlock()
	return ki.failed
}

// release wakes everyone waiting for the first keyframes, once: with err == nil when they
// arrived, or with the reason the extraction failed before any arrived. It reports whether this
// call released them (false: they were already released).
func (ki *KeyframeIndex) release(err error) (released bool) {
	ki.readyOnce.Do(func() {
		ki.err = err
		ki.ready.Done()
		released = true
	})
	return released
}

// wait blocks until the first keyframes arrived or the extraction failed.
func (ki *KeyframeIndex) wait() error {
	ki.ready.Wait()
	return ki.err
}

// savedKeyframes is the keyframes.json file: the index's exported fields, copied under its lock
// (marshalling the index itself would copy its lock and wait group while requests use them).
type savedKeyframes struct {
	Sha       string    `json:"sha"`
	Keyframes []float64 `json:"keyframes"`
	IsDone    bool      `json:"isDone"`
}

func (ki *KeyframeIndex) save(path string) {
	ki.mu.RLock()
	file := savedKeyframes{Sha: ki.Sha, Keyframes: append([]float64(nil), ki.Keyframes...), IsDone: ki.IsDone}
	ki.mu.RUnlock()
	_ = saveInfo(path, &file)
}

// markDone marks the index complete, as far as the file could be read (cutShort: ffprobe stopped
// well before the end), in one step so no request sees it done but not yet cut short.
func (ki *KeyframeIndex) markDone(cutShort bool) {
	ki.mu.Lock()
	defer ki.mu.Unlock()
	ki.IsDone = true
	ki.cutShort = cutShort
	// No keyframe comes any more: drop the listeners, which hold their pipelines' segment tables.
	ki.listeners = nil
}

// Get returns the keyframe timestamp
func (ki *KeyframeIndex) Get(idx int32) float64 {
	ki.mu.RLock()
	defer ki.mu.RUnlock()
	return ki.Keyframes[idx]
}

// Slice returns a copy of keyframe timestamps
func (ki *KeyframeIndex) Slice(start, end int32) []float64 {
	if end <= start {
		return nil
	}
	ki.mu.RLock()
	defer ki.mu.RUnlock()
	out := make([]float64, end-start)
	copy(out, ki.Keyframes[start:end])
	return out
}

// Length returns number of keyframes and status
func (ki *KeyframeIndex) Length() (int32, bool) {
	ki.mu.RLock()
	length, isDone, after := int32(len(ki.Keyframes)), ki.IsDone, ki.afterLength
	ki.mu.RUnlock()
	if after != nil {
		after()
	}
	return length, isDone
}

// Follow calls fn with the keyframes known now and, while the extraction goes on, again with all
// of them after each new batch. Both happen under the index's lock, so fn misses none: keyframes
// that arrive right after a caller read Length and before it registered a listener (as
// AddListener did, #332) can't be lost. fn must not call back into the index.
func (ki *KeyframeIndex) Follow(fn func(keyframes []float64)) {
	ki.mu.Lock()
	defer ki.mu.Unlock()
	fn(ki.Keyframes)
	if !ki.IsDone && ki.failed == nil {
		ki.listeners = append(ki.listeners, fn)
	}
}

func (ki *KeyframeIndex) append(values []float64) {
	ki.mu.Lock()
	defer ki.mu.Unlock()
	ki.Keyframes = append(ki.Keyframes, values...)
	for _, fn := range ki.listeners {
		fn(ki.Keyframes)
	}
}

// keyframe cache (one per cassette)

type keyframeCache struct {
	entries sync.Map // map[string]*KeyframeIndex
	mu      sync.Mutex
	// ctx is the cassette's: Destroy cancels it, which kills the ffprobes still reading keyframes.
	ctx context.Context
	// stallTimeout is keyframeStallTimeout (tests shorten it).
	stallTimeout time.Duration
	// afterFailure runs once a failed extraction has told its waiters (a seam for tests; nil in
	// production).
	afterFailure func()
}

func newKeyframeCache(ctx context.Context) *keyframeCache {
	return &keyframeCache{ctx: ctx, stallTimeout: keyframeStallTimeout}
}

// clear removes cached indexes
func (kc *keyframeCache) clear() {
	kc.entries.Range(func(key, _ any) bool {
		kc.entries.Delete(key)
		return true
	})
}

// getOrExtractKeyframes returns a keyframe index once its first keyframes are known, or the
// reason they could not be read (ffprobe can't start, fails, stalls or is stopped by Destroy, or
// reads nothing and the duration fallback fails). A failed index is removed from the cache, so the
// next request tries again; one that fails after its first keyframes is marked failed as well.
func (kc *keyframeCache) getOrExtractKeyframes(
	path string,
	hash string,
	duration float64,
	settings *Settings,
	logger *zerolog.Logger,
) (*KeyframeIndex, error) {
	if v, ok := kc.entries.Load(hash); ok {
		ki := v.(*KeyframeIndex)
		if !ki.changedSinceCutShort(path) {
			return ki, ki.wait()
		}
		// A cut-off file that changed since: read it again (no lock held while it is stat'ed).
		kc.entries.CompareAndDelete(hash, ki)
	}

	kc.mu.Lock()
	if v, ok := kc.entries.Load(hash); ok {
		kc.mu.Unlock()
		ki := v.(*KeyframeIndex)
		return ki, ki.wait()
	}

	ki := &KeyframeIndex{Sha: hash}
	ki.ready.Add(1)
	kc.entries.Store(hash, ki)
	kc.mu.Unlock()

	// failed forgets the index and tells its waiters err (see below).
	failed := func(err error) {
		// Forget it first, so the next request tries again (it was not saved to keyframes.json):
		// a waiter woken below may ask again at once, and must not find the failed index still
		// cached (#265). Then, before the first keyframes: wake the waiters with the error. After
		// them: the index is incomplete for good, mark it failed (its session answers this error).
		kc.entries.CompareAndDelete(hash, ki)
		if !ki.release(err) {
			ki.fail(err)
		}
		if kc.afterFailure != nil {
			kc.afterFailure()
		}
	}

	go func() {
		// A panic fails the extraction like an ffprobe error: no waiter is left waiting, and the
		// next request reads the file again. ffprobe is reaped by extractKeyframes' own defers. An
		// index already complete (read from the disk cache, or the panic came while saving it) is
		// kept, and its waiters are released if they weren't yet (release runs once).
		defer util.HandlePanicInModuleThen(panicModule, func() {
			if _, done := ki.Length(); done {
				ki.release(nil)
			} else {
				failed(fmt.Errorf("cassette: failed to read the keyframes: %w", errPanicked("reading the keyframes")))
			}
		})
		runHook(settings.hooks.extraction)
		diskPath := filepath.Join(settings.StreamDir, hash, "keyframes.json")

		// Try disk cache first
		if err := getSavedInfo(diskPath, ki); err == nil {
			logger.Trace().Msg("cassette: keyframes disk cache HIT")
			runHook(settings.hooks.diskCacheHit)
			ki.release(nil)
			return
		}

		// Extract from the file
		ki.setReadStamp(stampOf(path))
		err := extractKeyframes(kc.ctx, kc.stallTimeout, settings.FFprobe, settings.FfprobePath, path, duration, ki, hash, logger)
		if err == nil {
			ki.save(diskPath)
			return
		}
		if errors.Is(err, errReadCutShort) {
			// Served as it is (play as far as the file goes) and kept in memory, never saved: it
			// is read again once the file changes.
			logger.Warn().Err(err).Str("path", path).Msg("cassette: keyframes read only up to where the file ends, not saving them")
			return
		}
		if errors.Is(err, ErrDestroyed) {
			// Stopped on purpose (a settings save, a new stream, a shutdown): not a failure.
			logger.Debug().Err(err).Str("path", path).Msg("cassette: keyframe extraction stopped with its transcoder")
		} else {
			logger.Error().Err(err).Str("path", path).Msg("cassette: failed to read the keyframes")
		}
		failed(fmt.Errorf("cassette: failed to read the keyframes: %w", err))
	}()

	return ki, ki.wait()
}

// extractKeyframes probes the file for keyframes. ffprobe is killed when ctx is cancelled
// (Destroy) or when it prints nothing for stallTimeout, and its exit error is returned: a
// truncated read is never marked done. ffprobe exits 0 on a cut-off file: a read that reported
// an error and stops well before duration (the file's, 0 if unknown) is marked done (the file
// plays as far as it goes) and returns errReadCutShort, so it is not saved.
func extractKeyframes(
	ctx context.Context,
	stallTimeout time.Duration,
	probe *videofile.FFprobe,
	ffprobePath string,
	path string,
	duration float64,
	ki *KeyframeIndex,
	hash string,
	logger *zerolog.Logger,
) error {
	defer printExecTime(logger, "ffprobe keyframe analysis for %s", path)()

	probeBin := ffprobePath
	if probeBin == "" {
		probeBin = "ffprobe"
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stall := time.AfterFunc(stallTimeout, func() {
		cancel(fmt.Errorf("%w: no output for %s", errFfprobeStalled, stallTimeout))
	})
	defer stall.Stop()

	cmd := util.NewCmdCtx(
		ctx,
		probeBin,
		"-loglevel", "error",
		"-select_streams", "v:0",
		"-show_entries", "packet=pts_time,flags",
		"-of", "csv=print_section=0",
		path,
	)
	cmd.Env = loopbackEnv(path) // the loopback URL's secret never goes through a proxy
	var stderr strings.Builder
	cmd.Stderr = &stderr
	// Don't let Wait hang on output a killed ffprobe's children still hold.
	cmd.WaitDelay = 5 * time.Second

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		if cause := context.Cause(ctx); cause != nil {
			return fmt.Errorf("ffprobe was stopped: %w", cause) // Destroy ran before it started
		}
		return err
	}
	// A cancelled ffprobe is killed, but a read blocked on its output (a child that inherited it)
	// would still wait: close our end so the scan below returns.
	stopRead := context.AfterFunc(ctx, func() { _ = stdout.Close() })
	defer stopRead()

	// Reap ffprobe whatever happens below (it stops early on a parse error or a "N/A" packet).
	waited := false
	defer func() {
		if !waited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	scanner := bufio.NewScanner(stdout)
	buf := make([]float64, 0, 1000)
	batchSize := 100
	flushed := int32(0)
	lastKeyframe := -1.0

	flush := func(final bool) {
		if len(buf) == 0 && !final {
			return
		}
		ki.append(buf)
		flushed += int32(len(buf))
		ki.release(nil)
		buf = buf[:0]
		// After the first 500 keyframes increase batch size to reduce
		// listener overhead on long files
		if flushed >= 500 {
			batchSize = 500
		}
	}

	var cutShort error
	stoppedEarly := false
	for scanner.Scan() {
		stall.Reset(stallTimeout)
		line := scanner.Text()
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ",", 2)
		if len(parts) < 2 {
			continue
		}
		pts, flags := parts[0], parts[1]
		if pts == "N/A" {
			stoppedEarly = true
			break
		}
		if len(flags) == 0 || flags[0] != 'K' {
			continue
		}
		fpts, err := strconv.ParseFloat(pts, 64)
		if err != nil {
			return err
		}
		buf = append(buf, fpts)
		lastKeyframe = fpts
		if len(buf) >= batchSize {
			flush(false)
		}
	}
	scanErr := scanner.Err()

	// ffprobe must have read the whole file: a kill (Destroy, stall) or a failure mid-file leaves
	// a truncated index, which must not be marked done or saved.
	if !stoppedEarly {
		waited = true
		waitErr := cmd.Wait()
		stall.Stop()
		if waitErr != nil || scanErr != nil {
			if cause := context.Cause(ctx); cause != nil {
				return fmt.Errorf("ffprobe was stopped: %w", cause)
			}
			if waitErr != nil {
				return fmt.Errorf("ffprobe failed: %w: %s", waitErr, logging.RedactText(strings.TrimSpace(stderr.String())))
			}
			return fmt.Errorf("reading ffprobe's output: %w", scanErr)
		}
		// On a cut-off file (or a read error) ffprobe prints the keyframes it could read, reports
		// the error ("File ended prematurely") and still exits 0. Errors are all it prints
		// (-loglevel error), but a damaged frame in a file read to the end is one too: only a
		// read that also stops well before the end is cut short.
		if msg := logging.RedactText(strings.TrimSpace(stderr.String())); msg != "" && lastKeyframe >= 0 && duration > 0 &&
			lastKeyframe < duration-keyframeEndTolerance {
			cutShort = fmt.Errorf("%w: it stopped reading at %.0f s of %.0f s: %s", errReadCutShort, lastKeyframe, duration, msg)
		}
	}

	// Handle files with <=1 keyframe, cut off or not (as before #258): one segment for the whole
	// file would start slowly and carry a wrong duration. A cut-off one is still not saved.
	if flushed == 0 && len(buf) < 2 {
		// The second ffprobe runs under the same context: Destroy kills it too.
		dummy, err := makeDummyKeyframes(ctx, probe, ffprobePath, path, hash)
		if err != nil {
			if cause := context.Cause(ctx); cause != nil {
				return fmt.Errorf("ffprobe was stopped: %w", cause)
			}
			return err
		}
		buf = dummy
	}

	flush(true)
	ki.markDone(cutShort != nil)
	return cutShort
}

// makeDummyKeyframes at 2s intervals. ffprobe is killed when ctx is done (Destroy) or after its
// own timeout.
func makeDummyKeyframes(ctx context.Context, probe *videofile.FFprobe, ffprobePath, path, hash string) ([]float64, error) {
	const interval = 2.0
	info, err := probe.FfprobeGetInfoContext(ctx, ffprobePath, path, hash)
	if err != nil {
		return nil, err
	}
	n := int(float64(info.Duration)/interval) + 1
	out := make([]float64, n)
	for i := range out {
		out[i] = float64(i) * interval
	}
	return out, nil
}
