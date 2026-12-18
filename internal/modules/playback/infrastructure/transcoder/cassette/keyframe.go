package cassette

import (
	"bufio"
	"fmt"
	"path/filepath"
	"seanime/internal/modules/playback/infrastructure/transcoder/videofile"
	"seanime/internal/util"
	"strconv"
	"strings"
	"sync"

	"github.com/rs/zerolog"
)

// KeyframeIndex holds extracted keyframe timestamps
type KeyframeIndex struct {
	Sha       string    `json:"sha"`
	Keyframes []float64 `json:"keyframes"`
	IsDone    bool      `json:"isDone"`

	mu        sync.RWMutex
	ready     sync.WaitGroup
	readyOnce sync.Once
	// err is why the first keyframes could not be read (set once, before ready is released).
	err       error
	listeners []func(keyframes []float64)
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

func (ki *KeyframeIndex) markDone() {
	ki.mu.Lock()
	defer ki.mu.Unlock()
	ki.IsDone = true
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
	defer ki.mu.RUnlock()
	return int32(len(ki.Keyframes)), ki.IsDone
}

// AddListener registers a callback for new keyframes
func (ki *KeyframeIndex) AddListener(fn func([]float64)) {
	ki.mu.Lock()
	defer ki.mu.Unlock()
	ki.listeners = append(ki.listeners, fn)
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
}

// clear removes cached indexes
func (kc *keyframeCache) clear() {
	kc.entries.Range(func(key, _ any) bool {
		kc.entries.Delete(key)
		return true
	})
}

// getOrExtractKeyframes returns a keyframe index once its first keyframes are known, or the
// reason they could not be read (ffprobe can't start, or reads nothing and the duration fallback
// fails). A failed index is removed from the cache, so the next request tries again.
func (kc *keyframeCache) getOrExtractKeyframes(
	path string,
	hash string,
	settings *Settings,
	logger *zerolog.Logger,
) (*KeyframeIndex, error) {
	if v, ok := kc.entries.Load(hash); ok {
		ki := v.(*KeyframeIndex)
		return ki, ki.wait()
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

	go func() {
		diskPath := filepath.Join(settings.StreamDir, hash, "keyframes.json")

		// Try disk cache first
		if err := getSavedInfo(diskPath, ki); err == nil {
			logger.Trace().Msg("cassette: keyframes disk cache HIT")
			ki.release(nil)
			return
		}

		// Extract from the file
		err := extractKeyframes(settings.FFprobe, settings.FfprobePath, path, ki, hash, logger)
		if err == nil {
			ki.save(diskPath)
			return
		}
		logger.Error().Err(err).Str("path", path).Msg("cassette: failed to read the keyframes")
		// Before the first keyframes: wake the waiters with the error and forget the index (the next
		// request tries again). After them, the index keeps what it read.
		if ki.release(fmt.Errorf("cassette: failed to read the keyframes: %w", err)) {
			kc.entries.CompareAndDelete(hash, ki)
		}
	}()

	return ki, ki.wait()
}

// extractKeyframes probes the file for keyframes
func extractKeyframes(
	probe *videofile.FFprobe,
	ffprobePath string,
	path string,
	ki *KeyframeIndex,
	hash string,
	logger *zerolog.Logger,
) error {
	defer printExecTime(logger, "ffprobe keyframe analysis for %s", path)()

	probeBin := ffprobePath
	if probeBin == "" {
		probeBin = "ffprobe"
	}

	cmd := util.NewCmd(
		probeBin,
		"-loglevel", "error",
		"-select_streams", "v:0",
		"-show_entries", "packet=pts_time,flags",
		"-of", "csv=print_section=0",
		path,
	)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	// Reap ffprobe whatever happens below (it stops early on a parse error or a "N/A" packet).
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	scanner := bufio.NewScanner(stdout)
	buf := make([]float64, 0, 1000)
	batchSize := 100
	flushed := int32(0)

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

	for scanner.Scan() {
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
		if len(buf) >= batchSize {
			flush(false)
		}
	}

	// Handle files with <=1 keyframe
	if flushed == 0 && len(buf) < 2 {
		dummy, err := makeDummyKeyframes(probe, ffprobePath, path, hash)
		if err != nil {
			return err
		}
		buf = dummy
	}

	flush(true)
	ki.markDone()
	return nil
}

// makeDummyKeyframes at 2s intervals
func makeDummyKeyframes(probe *videofile.FFprobe, ffprobePath, path, hash string) ([]float64, error) {
	const interval = 2.0
	info, err := probe.FfprobeGetInfo(ffprobePath, path, hash)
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
