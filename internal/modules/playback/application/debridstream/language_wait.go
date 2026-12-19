package debridstream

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
	"seanime/internal/events"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/shared/logging"
	"strings"
	"sync"
	"time"
)

// LanguageWaitEnvVar sets how long a stream start waits for an uncached release with the
// profile's subtitle language (Go duration, default 3m, at most 15m: the start policy's
// LanguageWaitLimit, domain/startpolicy.go).
const LanguageWaitEnvVar = "SEANIME_AUTOSELECT_LANGUAGE_WAIT"

// errLanguageWait is the cause of a wait that gave up.
var errLanguageWait = errors.New("language wait gave up")

// languageWaitLimit reads LanguageWaitEnvVar.
func languageWaitLimit() time.Duration {
	v := strings.TrimSpace(os.Getenv(LanguageWaitEnvVar))
	if v == "" {
		return domain.DefaultLanguageWait
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return domain.DefaultLanguageWait
	}
	return min(d, domain.MaxLanguageWait)
}

// languageWait ends its context when the release isn't ready within the limit or
// its download progress doesn't change for the stall; the start policy decides
// (StartPolicy.LanguageWaitGivesUp).
type languageWait struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
	policy domain.StartPolicy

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
	policy := domain.StartPolicy{LanguageWaitLimit: limit, LanguageStall: stall}
	w := &languageWait{ctx: ctx, cancel: cancel, policy: policy, percent: -1, lastChange: time.Now(), done: make(chan struct{})}
	go w.watch()
	return w
}

func (w *languageWait) watch() {
	start := time.Now()
	tick := time.NewTicker(w.policy.LanguageWaitCheck())
	defer tick.Stop()
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-w.done:
			return
		case <-tick.C:
			w.mu.Lock()
			if reason, gaveUp := w.policy.LanguageWaitGivesUp(time.Since(start), time.Since(w.lastChange), w.stallPaused, w.percent); gaveUp {
				w.reason = reason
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

// waitingMessage is the status text while the release is prepared: "Downloading the Spanish
// release… 37%". It never names the service: clients mustn't learn which one the server uses.
func waitingMessage(language string, percent int) string {
	return fmt.Sprintf("Downloading the %s release… %d%%", language, percent)
}

// providerName names the debrid service in the server's logs (never in what a client reads).
func providerName(id string) string {
	switch strings.ToLower(id) {
	case "torbox":
		return "TorBox"
	case "realdebrid":
		return "Real-Debrid"
	}
	return "the debrid service"
}

// fallbackStart is what startFallback needs from the stream start: where its events go, its
// slot, the service, the wait that gave up, the releases and the result so far.
type fallbackStart struct {
	ws           events.WSEventManagerInterface
	slot         *streamSlot
	run          *startRun
	provider     debrid.Provider
	links        StreamLinkProvider
	opts         *StartStreamOptions
	wait         *languageWait
	itemCh       chan debrid.TorrentItem
	serviceName  string
	waitLanguage string
	fallback     *playbackTorrent

	selected  *hibiketorrent.AnimeTorrent
	fileId    string
	filepath  string
	streamUrl string
	err       error
}

// startFallback runs when the release waited for (the profile's subtitle language) wasn't
// ready in time or failed: it says why, adds the best instantly available release and asks
// for its link. The waited-for release stays in the account. It returns the release, file and
// link the stream goes on with (the ones given when the fallback can't be added).
func (s *StreamManager) startFallback(ctx context.Context, f fallbackStart) (selectedTorrent *hibiketorrent.AnimeTorrent, fileId, filepath, streamUrl string, err error) {
	selectedTorrent, fileId, filepath, streamUrl, err = f.selected, f.fileId, f.filepath, f.streamUrl, f.err
	fallback := f.fallback
	reason, gaveUp := f.wait.gaveUp()
	if gaveUp {
		f.run.move(domain.StartStalled, reason)
	} else {
		reason = logging.RedactText(err.Error()) // #272: logged below
	}
	f.run.move(domain.StartAdding, fmt.Sprintf("the %s release wasn't ready (%s): adding another release", f.waitLanguage, reason))
	s.repository.logger.Info().Msgf("debridstream: %s did not prepare the %s release %q (%s); starting %q instead",
		f.serviceName, f.waitLanguage, selectedTorrent.Name, reason, fallback.torrent.Name)
	f.ws.SendEvent(events.DebridStreamState, StreamState{
		Status:      StreamStatusDownloading,
		TorrentName: fallback.torrent.Name,
		Message:     fmt.Sprintf("%s release not ready, starting another release…", f.waitLanguage),
	})
	if f.opts.PlaybackType == PlaybackTypeNativePlayer {
		s.repository.directStreamManager.UpdateOpenStep(f.opts.ClientId, fmt.Sprintf("%s not ready yet, playing another release", f.waitLanguage))
	}
	// The waited-for torrent stays in the account: the service keeps
	// preparing it, so the next play can find it cached.
	fallbackId, addErr := f.provider.AddTorrent(debrid.AddTorrentOptions{
		MagnetLink:   fallback.torrent.MagnetLink,
		InfoHash:     fallback.torrent.InfoHash,
		SelectFileId: fallback.fileId,
	})
	if addErr != nil {
		err = fmt.Errorf("could not add the fallback release: %w", addErr)
	} else {
		f.slot.setTorrentItemId(fallbackId)
		selectedTorrent, fileId, filepath = fallback.torrent, fallback.fileId, fallback.filepath
		f.run.move(domain.StartWaitingLink, "asking the service for the other release's link")
		streamUrl, err = f.links.StreamLink(ctx, fallbackId, fileId, f.itemCh)
	}

	return selectedTorrent, fileId, filepath, streamUrl, err
}
