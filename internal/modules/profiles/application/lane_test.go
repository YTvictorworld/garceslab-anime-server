package application

import (
	"context"
	"errors"
	profiles "seanime/internal/modules/profiles/contracts"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlaybackLane(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l := &PlaybackLane{now: func() time.Time { return now }}
	a, b := &Profile{ID: 1}, &Profile{ID: 2}
	active := false
	l.SetActiveFunc(func() bool { return active })
	var acquired []int64
	l.SetOnAcquire(func(p *Profile) {
		if p == nil {
			acquired = append(acquired, 0)
		} else {
			acquired = append(acquired, p.ID)
		}
	})

	require.NoError(t, l.Acquire(a))
	assert.Equal(t, int64(1), l.OwnerID())
	assert.ErrorIs(t, l.Acquire(b), ErrPlaybackBusy, "grace period while the stream is prepared")
	assert.ErrorIs(t, l.Acquire(nil), ErrPlaybackBusy)
	require.NoError(t, l.Acquire(a), "same profile: replaces its own playback")

	now = now.Add(2 * laneGrace)
	active = true
	assert.ErrorIs(t, l.Acquire(b), ErrPlaybackBusy, "A is playing")
	active = false
	require.NoError(t, l.Acquire(b), "A finished: B takes the lane")
	assert.Equal(t, int64(2), l.OwnerID())
	assert.Equal(t, []int64{1, 1, 2}, acquired)

	// The owner stays after the playback (late progress updates still go to it).
	ctx := l.Context(context.Background())
	assert.Equal(t, int64(2), profiles.IDFromContext(ctx))
	// A request context keeps its own profile.
	assert.Equal(t, int64(1), profiles.IDFromContext(l.Context(profiles.WithProfile(context.Background(), a))))

	l.ForgetProfile(2)
	assert.Zero(t, l.OwnerID())
	require.NoError(t, l.Acquire(a))
}

func TestLaneCapacityAndActiveOwner(t *testing.T) {
	now := time.Date(2026, 11, 24, 20, 0, 0, 0, time.UTC)
	l := &PlaybackLane{now: func() time.Time { return now }}
	_, busy := l.ActiveOwner()
	assert.False(t, busy)

	full := errors.New("LANES_FULL: test")
	var askedFor string
	l.SetCapacityFunc(func(p *Profile, clientID string) error {
		askedFor = clientID
		if p != nil && p.ID == 3 {
			return full
		}
		return nil
	})
	assert.ErrorIs(t, l.AcquireFor(&Profile{ID: 3, Name: "Carl"}, "web"), full)
	assert.Equal(t, "web", askedFor)
	assert.Equal(t, int64(0), l.OwnerID(), "a full server gives the lane to nobody")

	assert.NoError(t, l.AcquireFor(&Profile{ID: 1, Name: "Ana"}, "tv"))
	p, busy := l.ActiveOwner()
	assert.True(t, busy)
	assert.Equal(t, int64(1), p.ID)

	now = now.Add(laneGrace + time.Second)
	_, busy = l.ActiveOwner()
	assert.False(t, busy, "after the grace, only an active media core session keeps it")
	l.SetActiveFunc(func() bool { return true })
	_, busy = l.ActiveOwner()
	assert.True(t, busy)
}
