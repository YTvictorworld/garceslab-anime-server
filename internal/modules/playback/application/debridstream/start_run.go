package debridstream

// Refactor step S-15 (e), plan §4.6 bis: each stream start walks the domain's state machine
// (domain/startstream.go). startRun records the start's steps, each with its reason, as the start
// goes; the debrid-stream-state events, the slots and the viewer-session effects are the same as
// before. The states aren't sent anywhere yet (the TV keeps reading the events).

import (
	"errors"
	"fmt"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/shared/logging"
	"sync"

	"github.com/rs/zerolog"
)

// startRun is one start's state machine. The start's goroutine and the one that forwards the
// download progress both move it, so it has its own lock (never held while calling out).
type startRun struct {
	mu      sync.Mutex
	machine *domain.StartMachine
	logger  *zerolog.Logger
}

// newStartRun begins a start's record in StartSelecting.
func (s *StreamManager) newStartRun() *startRun {
	run := &startRun{machine: domain.NewStartMachine(), logger: s.repository.logger}
	if s.onStartRun != nil {
		s.onStartRun(run)
	}
	return run
}

// move goes to state to for reason. A move the rules refuse is logged and skipped (the start goes
// on as before: the machine only describes it); a move after the start ended (a late failure of a
// cancelled start, a second failure) is skipped silently.
func (r *startRun) move(to domain.StartState, reason string) {
	r.moveIf(to, reason, false)
}

// moveOnce is move unless the start is already in state to (checked under the same lock).
func (r *startRun) moveOnce(to domain.StartState, reason string) {
	r.moveIf(to, reason, true)
}

func (r *startRun) moveIf(to domain.StartState, reason string, unlessThere bool) {
	// #272: reasons reach the client (an awaited start's answer: failure) and the log; they never
	// hold a provider's link or token, whatever error text they were built from. They keep the
	// debrid service's name for the log; failure() removes it for the client.
	reason = logging.RedactServiceText(reason)
	r.mu.Lock()
	from := r.machine.State()
	if unlessThere && from == to {
		r.mu.Unlock()
		return
	}
	err := r.machine.Move(to, reason)
	r.mu.Unlock()
	if err != nil && !errors.Is(err, domain.ErrStartEnded) && r.logger != nil {
		r.logger.Warn().Str("from", string(from)).Str("to", string(to)).Msg("debridstream: Unexpected stream start step")
	}
}

// report records the download progress the service sent (it counts only while the start waits
// for the service).
func (r *startRun) report(percent int) {
	r.mu.Lock()
	r.machine.Report(domain.DownloadProgress{Percent: percent})
	r.mu.Unlock()
}

func (r *startRun) state() domain.StartState {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.machine.State()
}

func (r *startRun) steps() []domain.StartStep {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.machine.Steps()
}

// failure is the start's failure as an error, with the reason of its last step (nil unless the
// start failed). A "noneAndAwait" start answers with it (#267); reasons never hold a link.
func (r *startRun) failure() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.machine.State() != domain.StartFailed {
		return nil
	}
	steps := r.machine.Steps()
	// What the client reads names no debrid service and holds no link (domain.ClientText).
	return fmt.Errorf("debridstream: Failed to start stream: %s", domain.ClientText(steps[len(steps)-1].Reason))
}

// refusedReason says why a start was refused its slot (takeSlotFor).
func refusedReason(err error) string {
	switch {
	case errors.Is(err, playback.ErrStartSuperseded):
		return "a newer start on this device replaced it"
	case errors.Is(err, playback.ErrStartSessionEnded):
		return "the device's viewing session ended"
	}
	return err.Error()
}
