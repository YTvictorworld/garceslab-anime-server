package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDefaultStartPolicy(t *testing.T) {
	p := DefaultStartPolicy()
	assert.Equal(t, 150*time.Millisecond, p.AddSettle)
	assert.Equal(t, 2*time.Second, p.FilesPoll)
	assert.Equal(t, 2*time.Hour, p.FilesLimit, "only a safety net: the stall cuts a stuck download")
	assert.Equal(t, 45*time.Second, p.FilesStall, "the same stall window as the language wait")
	assert.Equal(t, 5*time.Minute, p.FilesSlowPhaseStall, "fetching the metadata, processing at 100 %")
	assert.Equal(t, 10*time.Minute, p.FilesNoDataLimit, "peers coming and going without a byte")
	assert.Equal(t, 5, p.FilesReadFailures)
	assert.Equal(t, 3*time.Minute, p.LanguageWaitLimit)
	assert.Equal(t, 45*time.Second, p.LanguageStall)
	assert.Equal(t, time.Second, p.LanguageWaitCheck())
}

func TestLanguageWaitCheck(t *testing.T) {
	p := StartPolicy{LanguageWaitLimit: time.Minute, LanguageStall: 2 * time.Second}
	assert.Equal(t, 500*time.Millisecond, p.LanguageWaitCheck())
	p = StartPolicy{LanguageWaitLimit: 100 * time.Millisecond, LanguageStall: time.Minute}
	assert.Equal(t, 25*time.Millisecond, p.LanguageWaitCheck())
	p = StartPolicy{LanguageWaitLimit: 8 * time.Millisecond, LanguageStall: 8 * time.Millisecond}
	assert.Equal(t, 10*time.Millisecond, p.LanguageWaitCheck(), "at least 10 ms")
}

// The waits are decided without a clock: hours of waiting are tested in microseconds (#78).
func TestLanguageWaitGivesUp(t *testing.T) {
	def := DefaultStartPolicy()
	long := def
	long.LanguageWaitLimit = MaxLanguageWait
	tests := []struct {
		name          string
		policy        StartPolicy
		elapsed       time.Duration
		sinceProgress time.Duration
		paused        bool
		percent       int
		want          string
	}{
		{"downloading and moving", def, time.Minute, 10 * time.Second, false, 30, ""},
		{"stalled 45 s", def, time.Minute, 45 * time.Second, false, 37, "no download progress for 45s (at 37%)"},
		{"stalled before any progress", def, time.Minute, time.Minute, false, -1, "no download progress for 45s (at 0%)"},
		{"stalled 3 min, but the limit comes first", def, 3 * time.Minute, 3 * time.Minute, false, 12, "not ready after 3m0s"},
		{"metadata being fetched: the stall isn't counted", def, 2 * time.Minute, 2 * time.Minute, true, -1, ""},
		{"metadata being fetched: the limit still is", def, 3 * time.Minute, 3 * time.Minute, true, -1, "not ready after 3m0s"},
		{"one hour downloading, limit 3 min", def, time.Hour, time.Second, false, 99, "not ready after 3m0s"},
		{"14 min downloading under the longest limit", long, 14 * time.Minute, time.Second, false, 90, ""},
		{"the longest limit", long, 15 * time.Minute, time.Second, false, 95, "not ready after 15m0s"},
		{"short test limits are rounded to ms", StartPolicy{LanguageWaitLimit: time.Minute, LanguageStall: 150*time.Millisecond + 300*time.Microsecond}, time.Second, time.Second, false, 5, "no download progress for 150ms (at 5%)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reason, gaveUp := tt.policy.LanguageWaitGivesUp(tt.elapsed, tt.sinceProgress, tt.paused, tt.percent)
			assert.Equal(t, tt.want, reason)
			assert.Equal(t, tt.want != "", gaveUp)
		})
	}
}

// What counts as download progress for the stall cutoff of a release added without its file
// list.
func TestDownloadSnapshotMoved(t *testing.T) {
	base := DownloadSnapshot{Reported: true, State: "downloading", Done: 0.25, Bytes: 250, Seeders: 3}
	with := func(change func(*DownloadSnapshot)) DownloadSnapshot {
		s := base
		change(&s)
		return s
	}
	tests := []struct {
		name string
		prev DownloadSnapshot
		next DownloadSnapshot
		want bool
	}{
		{"nothing changed", base, base, false},
		{"the fraction moved", base, with(func(s *DownloadSnapshot) { s.Done = 0.2501 }), true},
		{"the bytes moved", base, with(func(s *DownloadSnapshot) { s.Bytes = 251 }), true},
		{"a seeder came", base, with(func(s *DownloadSnapshot) { s.Seeders = 4 }), true},
		{"a seeder left", base, with(func(s *DownloadSnapshot) { s.Seeders = 2 }), true},
		{"the service's state changed", base, with(func(s *DownloadSnapshot) { s.State = "stalled (no seeds)" }), true},
		{"bytes are coming although the fraction didn't move (slow refresh, big pack)", base, with(func(s *DownloadSnapshot) { s.Speed = 120_000 }), true},
		{"a peer came", base, with(func(s *DownloadSnapshot) { s.Peers = 1 }), true},
		{"peers that stay connected sending nothing (real TorBox: 0.6 %, 2 peers, speed 0)", with(func(s *DownloadSnapshot) { s.Peers = 2 }), with(func(s *DownloadSnapshot) { s.Peers = 2 }), false},
		{"the first report", DownloadSnapshot{}, base, true},
		{"the service tells nothing", DownloadSnapshot{}, DownloadSnapshot{}, false},
		{"the service stopped telling", base, DownloadSnapshot{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.next.Moved(tt.prev))
		})
	}
	assert.Equal(t, 25, base.Percent())
}

// The wait for the file list of a release added without it: cut when the download stops
// moving, not at a fixed limit; the ceiling is only a safety net. Decided without a clock, so
// an hour of downloading is tested in microseconds (#78).
func TestFilesWaitGivesUp(t *testing.T) {
	def := DefaultStartPolicy()
	moving := DownloadSnapshot{Reported: true, State: "downloading", Done: 0.37}
	tests := []struct {
		name          string
		elapsed       time.Duration
		sinceProgress time.Duration
		last          DownloadSnapshot
		want          string
		stalled       bool
	}{
		{"downloading and moving", time.Minute, 10 * time.Second, moving, "", false},
		{"no progress for 45 s", time.Minute, 45 * time.Second, moving, "the download stopped: no progress for 45s (at 37%)", true},
		{"stuck from the start", 45 * time.Second, 45 * time.Second, DownloadSnapshot{Reported: true, State: "downloading"}, "the download stopped: no progress for 45s (at 0%)", true},
		{"fetching the metadata for 2 min with no seeder: not cut", 2 * time.Minute, 2 * time.Minute, DownloadSnapshot{Reported: true, State: "metaDL"}, "", false},
		{"fetching the metadata for 5 min: cut", 5 * time.Minute, 5 * time.Minute, DownloadSnapshot{Reported: true, State: "metaDL"}, "the download stopped: no progress for 5m0s (at 0%)", true},
		{"processing at 100 % for 2 min, no file list yet: not cut", 30 * time.Minute, 2 * time.Minute, DownloadSnapshot{Reported: true, State: "completed", Done: 1}, "", false},
		{"processing state: not cut at 45 s", 30 * time.Minute, time.Minute, DownloadSnapshot{Reported: true, State: "processing", Done: 0.99}, "", false},
		{"at 100 % for 5 min: cut", 30 * time.Minute, 5 * time.Minute, DownloadSnapshot{Reported: true, State: "completed", Done: 1}, "the download stopped: no progress for 5m0s (at 100%)", true},
		{"one hour downloading and still moving: not cut", time.Hour, time.Second, moving, "", false},
		{"past the old 10 min limit and still moving: not cut", 11 * time.Minute, 2 * time.Second, moving, "", false},
		{"the ceiling", 2 * time.Hour, time.Second, moving, "the release's files were not found within 2h0m0s", false},
		{"the ceiling comes first", 2 * time.Hour, 2 * time.Hour, moving, "the release's files were not found within 2h0m0s", false},
		{"a service that tells nothing: only the ceiling", time.Hour, time.Hour, DownloadSnapshot{}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reason, stalled, gaveUp := def.FilesWaitGivesUp(tt.elapsed, tt.sinceProgress, tt.sinceProgress, tt.last)
			assert.Equal(t, tt.want, reason)
			assert.Equal(t, tt.stalled, stalled)
			assert.Equal(t, tt.want != "", gaveUp)
		})
	}
	short := StartPolicy{FilesLimit: time.Minute, FilesStall: 100*time.Millisecond + 300*time.Microsecond}
	reason, stalled, _ := short.FilesWaitGivesUp(time.Second, time.Second, time.Second, moving)
	assert.Equal(t, "the download stopped: no progress for 100ms (at 37%)", reason, "short test windows are rounded to ms")
	assert.True(t, stalled)
}

// Final review of #289: weak signs (peers or seeders coming and going, a moment of speed) keep
// the wait going only up to the no-data limit; real progress (bytes, fraction, state) resets it.
func TestFilesWaitGivesUpOnWeakSignsAlone(t *testing.T) {
	def := DefaultStartPolicy()
	last := DownloadSnapshot{Reported: true, State: "downloading", Done: 0.12, Peers: 3}
	tests := []struct {
		name                        string
		sinceProgress, sinceAdvance time.Duration
		want                        string
	}{
		{"peers come and go, 9 min without a byte: not yet", 2 * time.Second, 9 * time.Minute, ""},
		{"peers come and go, 10 min without a byte: cut", 2 * time.Second, 10 * time.Minute, "the download stopped: nothing downloaded for 10m0s (at 12%)"},
		{"bytes keep coming: an hour is fine", time.Second, time.Second, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reason, stalled, gaveUp := def.FilesWaitGivesUp(time.Hour, tt.sinceProgress, tt.sinceAdvance, last)
			assert.Equal(t, tt.want, reason)
			assert.Equal(t, tt.want != "", stalled)
			assert.Equal(t, tt.want != "", gaveUp)
		})
	}

	prev := DownloadSnapshot{Reported: true, State: "downloading", Done: 0.12, Peers: 3}
	peers := prev
	peers.Peers = 2
	assert.True(t, peers.Moved(prev), "a sign of life")
	assert.False(t, peers.Advanced(prev), "but no progress")
	speed := prev
	speed.Speed = 4096
	assert.True(t, speed.Moved(prev))
	assert.False(t, speed.Advanced(prev))
	bytes := prev
	bytes.Done = 0.1201
	assert.True(t, bytes.Advanced(prev))
}
