package debrid_client

// Garceslab Anime (#54): waiting for an uncached release with the profile's
// subtitle language, with a time limit and a fallback.
//
// With the profile's "Wait for the release with my language", auto-select can
// pick a release the debrid service hasn't cached yet (its name or tracks have
// the preferred subtitle language and no cached release has it). The stream
// start then adds it and waits for the service to download it, as for any
// uncached torrent, but not forever: when it isn't ready within the limit, or
// its progress stalls, the best instantly available release (the Fallback of
// the auto-select result) is added and streamed instead, and the reason is
// logged.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	// LanguageWaitEnvVar sets how long a stream start waits for an uncached
	// release with the profile's subtitle language (Go duration, default 3m).
	LanguageWaitEnvVar = "SEANIME_AUTOSELECT_LANGUAGE_WAIT"

	defaultLanguageWait  = 3 * time.Minute
	defaultLanguageStall = 45 * time.Second
	maxLanguageWait      = 15 * time.Minute
)

// languageStall is how long the download progress may stay unchanged before
// the wait gives up (a variable for tests).
var languageStall = defaultLanguageStall

// errLanguageWait is the cause of a wait that gave up.
var errLanguageWait = errors.New("language wait gave up")

// languageWaitLimit reads LanguageWaitEnvVar.
func languageWaitLimit() time.Duration {
	v := strings.TrimSpace(os.Getenv(LanguageWaitEnvVar))
	if v == "" {
		return defaultLanguageWait
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return defaultLanguageWait
	}
	return min(d, maxLanguageWait)
}

// languageWait ends its context when the release isn't ready within limit or
// its download progress doesn't change for stall.
type languageWait struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
	limit  time.Duration
	stall  time.Duration

	mu         sync.Mutex
	percent    int
	lastChange time.Time
	reason     string
	done       chan struct{}
	// stallPaused: the stall isn't counted (the service is fetching the release's
	// metadata, pending_files.go); the time limit still is.
	stallPaused bool
}

func newLanguageWait(parent context.Context, limit, stall time.Duration) *languageWait {
	ctx, cancel := context.WithCancelCause(parent)
	w := &languageWait{ctx: ctx, cancel: cancel, limit: limit, stall: stall, percent: -1, lastChange: time.Now(), done: make(chan struct{})}
	go w.watch()
	return w
}

func (w *languageWait) watch() {
	start := time.Now()
	tick := time.NewTicker(max(min(w.stall/4, w.limit/4, time.Second), 10*time.Millisecond))
	defer tick.Stop()
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-w.done:
			return
		case <-tick.C:
			w.mu.Lock()
			switch {
			case time.Since(start) >= w.limit:
				w.reason = fmt.Sprintf("not ready after %s", w.limit.Round(time.Millisecond))
			case !w.stallPaused && time.Since(w.lastChange) >= w.stall:
				w.reason = fmt.Sprintf("no download progress for %s (at %d%%)", w.stall.Round(time.Millisecond), max(w.percent, 0))
			}
			reason := w.reason
			w.mu.Unlock()
			if reason != "" {
				w.cancel(errLanguageWait)
				return
			}
		}
	}
}

// progress records the download progress the debrid service reports.
func (w *languageWait) progress(percent int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if percent != w.percent {
		w.percent = percent
		w.lastChange = time.Now()
	}
}

// pauseStall stops (true) or restarts (false) counting the stall; on restart the
// stall is counted from now.
func (w *languageWait) pauseStall(paused bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stallPaused = paused
	w.lastChange = time.Now()
}

// gaveUp tells whether the wait ended for the limit or a stall (not because
// the stream was cancelled), and why.
func (w *languageWait) gaveUp() (string, bool) {
	if !errors.Is(context.Cause(w.ctx), errLanguageWait) {
		return "", false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.reason, true
}

// stop ends the watcher (the release is ready, or the stream is over).
func (w *languageWait) stop() {
	select {
	case <-w.done:
	default:
		close(w.done)
	}
}

// waitingMessage is the status text while the release is prepared:
// "Waiting for TorBox to prepare the Spanish release… 37%".
func waitingMessage(provider, language string, percent int) string {
	return fmt.Sprintf("Waiting for %s to prepare the %s release… %d%%", provider, language, percent)
}

// providerName names the debrid service in status texts.
func providerName(id string) string {
	switch strings.ToLower(id) {
	case "torbox":
		return "TorBox"
	case "realdebrid":
		return "Real-Debrid"
	}
	return "the debrid service"
}

// setTorrentItemId records the torrent being streamed after a fallback.
func (sl *streamSlot) setTorrentItemId(id string) {
	sl.mu.Lock()
	sl.currentTorrentItemId = id
	sl.mu.Unlock()
}
