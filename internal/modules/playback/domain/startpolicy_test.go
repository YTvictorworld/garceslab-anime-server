package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDefaultStartPolicyKeepsTodaysWaits(t *testing.T) {
	p := DefaultStartPolicy()
	assert.Equal(t, 150*time.Millisecond, p.AddSettle)
	assert.Equal(t, 2*time.Second, p.FilesPoll)
	assert.Equal(t, 10*time.Minute, p.FilesLimit)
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
