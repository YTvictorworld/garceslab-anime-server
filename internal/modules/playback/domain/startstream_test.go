package domain

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func allStartStates() []StartState {
	return []StartState{StartSelecting, StartAdding, StartDownloading, StartChoosingFile, StartWaitingLink, StartReady, StartStalled, StartCancelled, StartFailed}
}

// TestCanMoveEveryPair checks every (from, to) pair against the table of plan §4.6 bis as the
// start uses it today: the only allowed moves are listed; every other pair is refused.
func TestCanMoveEveryPair(t *testing.T) {
	allowed := map[StartState][]StartState{
		// the release (and, when known, its file) is chosen; or the start ends here (superseded,
		// session ended, auto-select found nothing, the player was closed)
		StartSelecting: {StartAdding, StartCancelled, StartFailed},
		// the release is added and the service prepares it; the fallback release goes straight to
		// its link (its file is known)
		StartAdding: {StartDownloading, StartWaitingLink, StartCancelled, StartFailed},
		// the file list is pending, or the file is known and the link is asked for; the language
		// wait gives up, or the waited-for release fails and another one is added; the link can
		// come while the service still reports progress
		StartDownloading: {StartChoosingFile, StartWaitingLink, StartStalled, StartAdding, StartReady, StartCancelled, StartFailed},
		// the file is chosen; or the language wait's limit ends the wait for the file list
		StartChoosingFile: {StartWaitingLink, StartStalled, StartAdding, StartCancelled, StartFailed},
		// progress (the service downloads), the link, or the wait gives up
		StartWaitingLink: {StartDownloading, StartStalled, StartAdding, StartReady, StartCancelled, StartFailed},
		// the policy starts another release
		StartStalled: {StartAdding, StartCancelled, StartFailed},
		// the player can't load the file (#257), or the stream is cancelled before it's handed over
		StartReady:     {StartCancelled, StartFailed},
		StartCancelled: {},
		StartFailed:    {},
	}
	for _, from := range allStartStates() {
		ok := map[StartState]bool{}
		for _, to := range allowed[from] {
			ok[to] = true
		}
		for _, to := range allStartStates() {
			t.Run(fmt.Sprintf("%s→%s", from, to), func(t *testing.T) {
				assert.Equal(t, ok[to], CanMove(from, to))
			})
		}
	}
}

func TestStartStateEnded(t *testing.T) {
	for _, s := range allStartStates() {
		assert.Equal(t, s == StartCancelled || s == StartFailed, s.Ended(), s)
	}
}

// machineAt walks a new machine through path.
func machineAt(t *testing.T, path ...StartState) *StartMachine {
	t.Helper()
	m := NewStartMachine()
	for _, s := range path {
		require.NoError(t, m.Move(s, "test"))
	}
	return m
}

func TestStartMachinePaths(t *testing.T) {
	tests := []struct {
		name string
		path []StartState
	}{
		{"cached release, file known", []StartState{StartAdding, StartDownloading, StartWaitingLink, StartReady}},
		{"uncached, file list read after adding (#75)", []StartState{StartAdding, StartDownloading, StartChoosingFile, StartWaitingLink, StartReady}},
		{"language wait stalls, fallback (#54)", []StartState{StartAdding, StartDownloading, StartWaitingLink, StartStalled, StartAdding, StartWaitingLink, StartReady}},
		{"waited-for release fails, fallback (#54)", []StartState{StartAdding, StartDownloading, StartWaitingLink, StartAdding, StartWaitingLink, StartReady}},
		{"file list limit during a language wait", []StartState{StartAdding, StartDownloading, StartChoosingFile, StartStalled, StartAdding, StartWaitingLink, StartReady}},
		{"superseded before selecting (#256)", []StartState{StartCancelled}},
		{"auto-select finds nothing", []StartState{StartFailed}},
		{"add fails", []StartState{StartAdding, StartFailed}},
		{"replaced while adding", []StartState{StartAdding, StartCancelled}},
		{"link fails", []StartState{StartAdding, StartDownloading, StartWaitingLink, StartFailed}},
		{"player fails late (#257)", []StartState{StartAdding, StartDownloading, StartWaitingLink, StartReady, StartFailed}},
		{"cancelled while the files are awaited", []StartState{StartAdding, StartDownloading, StartChoosingFile, StartCancelled}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := machineAt(t, tt.path...)
			assert.Equal(t, tt.path[len(tt.path)-1], m.State())
			steps := m.Steps()
			require.Len(t, steps, len(tt.path))
			from := StartSelecting
			for i, st := range steps {
				assert.Equal(t, StartStep{From: from, To: tt.path[i], Reason: "test"}, st)
				from = tt.path[i]
			}
		})
	}
}

func TestStartMachineRefusesAndKeepsItsState(t *testing.T) {
	m := machineAt(t, StartAdding)
	err := m.Move(StartReady, "skipping the download")
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrStartMove), "%v", err)
	assert.Equal(t, StartAdding, m.State())
	assert.Len(t, m.Steps(), 1)

	m = machineAt(t, StartAdding, StartFailed)
	err = m.Move(StartFailed, "again")
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrStartEnded), "%v", err)
	err = m.Move(StartCancelled, "late cancel")
	assert.True(t, errors.Is(err, ErrStartEnded), "%v", err)
	assert.Equal(t, StartFailed, m.State())
	assert.Len(t, m.Steps(), 2)
}

func TestStartMachineReport(t *testing.T) {
	tests := []struct {
		name      string
		path      []StartState
		counts    bool
		wantState StartState
	}{
		{"while downloading", []StartState{StartAdding, StartDownloading}, true, StartDownloading},
		{"while asking for the link: the service downloads", []StartState{StartAdding, StartDownloading, StartWaitingLink}, true, StartDownloading},
		{"before the release is added", nil, false, StartSelecting},
		{"while adding", []StartState{StartAdding}, false, StartAdding},
		{"while the file list is awaited", []StartState{StartAdding, StartDownloading, StartChoosingFile}, false, StartChoosingFile},
		{"late, after the link", []StartState{StartAdding, StartDownloading, StartWaitingLink, StartReady}, false, StartReady},
		{"late, after a stall", []StartState{StartAdding, StartDownloading, StartStalled}, false, StartStalled},
		{"late, after the end", []StartState{StartAdding, StartDownloading, StartCancelled}, false, StartCancelled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := machineAt(t, tt.path...)
			before := len(m.Steps())
			assert.Equal(t, tt.counts, m.Report(DownloadProgress{Percent: 45}))
			assert.Equal(t, tt.wantState, m.State())
			if tt.counts {
				assert.Equal(t, 45, m.Progress().Percent)
			} else {
				assert.Equal(t, 0, m.Progress().Percent)
				assert.Len(t, m.Steps(), before, "an ignored report adds no step")
			}
		})
	}

	// A second report while downloading updates the progress without a new step.
	m := machineAt(t, StartAdding, StartDownloading, StartWaitingLink)
	require.True(t, m.Report(DownloadProgress{Percent: 10}))
	n := len(m.Steps())
	require.True(t, m.Report(DownloadProgress{Percent: 55}))
	assert.Len(t, m.Steps(), n)
	assert.Equal(t, 55, m.Progress().Percent)
	assert.Equal(t, StartStep{From: StartWaitingLink, To: StartDownloading, Reason: "the service is downloading the release"}, m.Steps()[n-1])
}

// A browser's start chooses its path between the link and ready (#100): only from waiting for
// the link (or the download that gives it), and only to ready, cancelled or failed.
func TestStartChoosingPath(t *testing.T) {
	for _, from := range []StartState{StartWaitingLink, StartDownloading} {
		if !CanMove(from, StartChoosingPath) {
			t.Fatalf("%s → choosing_path refused", from)
		}
	}
	for _, from := range []StartState{StartSelecting, StartAdding, StartChoosingFile, StartStalled, StartReady} {
		if CanMove(from, StartChoosingPath) {
			t.Fatalf("%s → choosing_path allowed", from)
		}
	}
	for to, want := range map[StartState]bool{StartReady: true, StartCancelled: true, StartFailed: true,
		StartWaitingLink: false, StartAdding: false, StartDownloading: false, StartChoosingPath: false} {
		if got := CanMove(StartChoosingPath, to); got != want {
			t.Fatalf("choosing_path → %s: %v, want %v", to, got, want)
		}
	}
	m := NewStartMachine()
	for _, to := range []StartState{StartAdding, StartWaitingLink, StartChoosingPath, StartReady} {
		if err := m.Move(to, "test"); err != nil {
			t.Fatal(err)
		}
	}
}
