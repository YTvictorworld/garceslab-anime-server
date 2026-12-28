// Package domain holds the playback module's rules that need neither the network, the database
// nor a clock: starting a stream as a state machine (startstream.go) and the waits it may take
// (startpolicy.go). Refactor step S-15 (e), plan §4.6 bis.
package domain

import (
	"errors"
	"fmt"
)

// StartState is a step of starting a debrid stream (plan §4.6 bis):
//
//	selecting → adding → downloading_in_debrid → choosing_file → waiting_link → (choosing_path →) ready
//	                              │                                   │
//	                              └──── cancelled / stalled / failed ──┘
//
// The names are the plan's; the strings are only for logs and tests (no route or event sends
// them yet).
type StartState string

const (
	// StartSelecting: choosing the release and, when its file list is known, its file
	// (auto-select, or analysing the release the user picked). Every start begins here; taking
	// the device's stream slot is part of it.
	StartSelecting StartState = "selecting"
	// StartAdding: adding the release to the debrid service (also the fallback release of a
	// language wait that gave up).
	StartAdding StartState = "adding"
	// StartDownloading: the service is preparing the release; it reports its download progress
	// here. With TorBox the file list and the link only come once the download ends (#75).
	StartDownloading StartState = "downloading_in_debrid"
	// StartChoosingFile: the release's file list wasn't known before adding it; waiting for the
	// service to have it, then choosing the episode's file in it.
	StartChoosingFile StartState = "choosing_file"
	// StartWaitingLink: the file is chosen; asking the service for the link, and checking that the
	// link plays when a plugin asks for it.
	StartWaitingLink StartState = "waiting_link"
	// StartChoosingPath: the link came for a browser that said what it plays (#100): choosing
	// whether it plays the file directly or through a playback session that repackages it.
	StartChoosingPath StartState = "choosing_path"
	// StartReady: the link was handed over (to the client, or to the server's player). The start
	// may still fail after it (the server's player can't load the file, #257).
	StartReady StartState = "ready"
	// StartStalled: a wait gave up (the release in the profile's subtitle language wasn't ready
	// in time, or its download made no progress, #54). The policy then starts another release.
	StartStalled StartState = "stalled"
	// StartCancelled: the start stopped without failing: a newer start replaced it, its viewer
	// session ended, the client cancelled or closed its player.
	StartCancelled StartState = "cancelled"
	// StartFailed: the start failed; the reason says why.
	StartFailed StartState = "failed"
)

// Ended reports whether nothing can follow the state.
func (s StartState) Ended() bool {
	return s == StartCancelled || s == StartFailed
}

// ErrStartEnded is a move from a state that ended the start (cancelled, failed).
var ErrStartEnded = errors.New("the stream start already ended")

// ErrStartMove is a move the start's rules don't allow.
var ErrStartMove = errors.New("the stream start can't move this way")

// CanMove reports whether a start in state from may go to state to. Staying in the same state is
// not a move (progress is reported with Report).
func CanMove(from, to StartState) bool {
	if from.Ended() {
		return false
	}
	switch to {
	case StartCancelled, StartFailed:
		return true // any running step can be cancelled or fail
	}
	switch from {
	case StartSelecting:
		return to == StartAdding
	case StartAdding:
		return to == StartDownloading || to == StartWaitingLink // the fallback release: its file is known
	case StartDownloading:
		return to == StartChoosingFile || to == StartWaitingLink || to == StartStalled || to == StartAdding || to == StartReady || to == StartChoosingPath
	case StartChoosingFile:
		return to == StartWaitingLink || to == StartStalled || to == StartAdding
	case StartWaitingLink:
		return to == StartDownloading || to == StartStalled || to == StartAdding || to == StartReady || to == StartChoosingPath
	case StartChoosingPath:
		return to == StartReady
	case StartStalled:
		return to == StartAdding
	case StartReady:
		return false // only cancelled or failed, above
	}
	return false
}

// StartStep is one move of a start, with its reason in plain words ("the service is still
// downloading", "no file for episode 5"). Reasons never hold a link: they may reach a log.
type StartStep struct {
	From   StartState
	To     StartState
	Reason string
}

// DownloadProgress is what the debrid service tells about the release it is preparing.
type DownloadProgress struct {
	Percent int
}

// StartMachine follows one start through its states. It is not safe for concurrent use: the
// caller guards it.
type StartMachine struct {
	state    StartState
	steps    []StartStep
	progress DownloadProgress
}

// NewStartMachine returns a start in StartSelecting.
func NewStartMachine() *StartMachine {
	return &StartMachine{state: StartSelecting}
}

// State is the current state.
func (m *StartMachine) State() StartState { return m.state }

// Steps returns the moves so far, oldest first.
func (m *StartMachine) Steps() []StartStep { return append([]StartStep(nil), m.steps...) }

// Progress is the last download progress reported while the service prepared the release.
func (m *StartMachine) Progress() DownloadProgress { return m.progress }

// Move goes to state to for reason. It fails with ErrStartEnded when the start already ended and
// with ErrStartMove when the rules don't allow the move; the state doesn't change then.
func (m *StartMachine) Move(to StartState, reason string) error {
	if m.state.Ended() {
		return fmt.Errorf("%w (%s, then %s)", ErrStartEnded, m.state, to)
	}
	if !CanMove(m.state, to) {
		return fmt.Errorf("%w: %s → %s", ErrStartMove, m.state, to)
	}
	m.steps = append(m.steps, StartStep{From: m.state, To: to, Reason: reason})
	m.state = to
	return nil
}

// Report records the download progress the service sent. It counts only while the start waits
// for the service (downloading, or asking for the link: the service then downloads, and the
// start goes back to downloading); a report that arrives after the start moved on (a late
// one) is ignored. It reports whether it counted.
func (m *StartMachine) Report(p DownloadProgress) bool {
	switch m.state {
	case StartDownloading:
	case StartWaitingLink:
		m.steps = append(m.steps, StartStep{From: m.state, To: StartDownloading, Reason: "the service is downloading the release"})
		m.state = StartDownloading
	default:
		return false
	}
	m.progress = p
	return true
}
