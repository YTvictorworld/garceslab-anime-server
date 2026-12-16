package shared_platform

import (
	"context"
	"errors"
	"seanime/internal/modules/catalog/contracts/anilist"
	"sync/atomic"
	"testing"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/stretchr/testify/assert"
)

// probeClient answers the health check's BaseAnimeByID(1): with err when set.
type probeClient struct {
	anilist.AnilistClient
	err   error
	calls atomic.Int32
}

func (p *probeClient) BaseAnimeByID(context.Context, *int, ...clientv2.RequestInterceptor) (*anilist.BaseAnimeByID, error) {
	p.calls.Add(1)
	return &anilist.BaseAnimeByID{}, p.err
}

// TestHealthCheck locks one run of the health check (the loop Start runs every 10 s).
func TestHealthCheck(t *testing.T) {
	h := NewHealth()
	assert.True(t, h.ShouldCache.Load(), "caching on by default")
	assert.True(t, h.IsWorking.Load(), "working by default")

	// Caching off: always marked working, nothing asked.
	h.ShouldCache.Store(false)
	h.IsWorking.Store(false)
	h.check()
	assert.True(t, h.IsWorking.Load())
	h.ShouldCache.Store(true)

	// Down without a client: marked working.
	h.IsWorking.Store(false)
	h.check()
	assert.True(t, h.IsWorking.Load())

	client := &probeClient{err: errors.New("down")}
	h.anilistClient.Store(anilist.AnilistClient(client))

	// Working: nothing asked.
	h.check()
	assert.Zero(t, client.calls.Load())

	// Down and the probe fails: still down, failures kept.
	h.IsWorking.Store(false)
	h.addFailureRecord(errFakeNetworkDown)
	h.check()
	assert.Equal(t, int32(1), client.calls.Load())
	assert.False(t, h.IsWorking.Load())
	assert.Equal(t, 1, h.getRecentFailureCount())

	// Down and the probe succeeds: working again, failures cleared.
	client.err = nil
	h.check()
	assert.True(t, h.IsWorking.Load())
	assert.Zero(t, h.getRecentFailureCount())
}

// TestHealthStartClose: the loops start once and Close stops them (more than once is fine).
func TestHealthStartClose(t *testing.T) {
	h := NewHealth()
	h.Start()
	h.Start()
	h.Close()
	h.Close()

	// Each health state is its own: another one is untouched.
	other := NewHealth()
	h.IsWorking.Store(false)
	assert.True(t, other.IsWorking.Load())
	other.Close() // never started
}
