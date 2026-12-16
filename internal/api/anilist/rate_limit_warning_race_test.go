package anilist

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
)

// Garceslab Anime (#195): every rate-limited request calls notifyAniListRateLimit, which read and
// wrote the time of the last warning toast without a lock (`go test -race` reported it). Now one
// caller at a time claims the toast, and only one per 10 seconds.
func TestRateLimitWarningIsClaimedOncePer10Seconds(t *testing.T) {
	sentRateLimitWarningAt.Store(0)
	t.Cleanup(func() { sentRateLimitWarningAt.Store(0) })
	logger := zerolog.Nop()

	now := time.Now()
	var won atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			notifyAniListRateLimit(&logger, 1) // the race detector checks this path
			if claimRateLimitWarning(now.Add(time.Minute)) {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.Equal(t, int32(1), won.Load(), "one toast per 10 seconds, even with concurrent callers")

	assert.False(t, claimRateLimitWarning(now.Add(time.Minute+10*time.Second)), "within 10 s")
	assert.True(t, claimRateLimitWarning(now.Add(time.Minute+11*time.Second)), "after 10 s")
}
