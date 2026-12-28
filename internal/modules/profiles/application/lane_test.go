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

// #250: AcquireForStart's release frees the lane only if that call took a free lane, nobody took
// it since and nothing plays through the server.
func TestLaneAcquireForStartRelease(t *testing.T) {
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	l := &PlaybackLane{now: func() time.Time { return now }}
	active := false
	l.SetActiveFunc(func() bool { return active })
	a, b := &Profile{ID: 1}, &Profile{ID: 2}

	release, err := l.AcquireForStart(a, "tv-a")
	require.NoError(t, err)
	assert.True(t, release(), "took a free lane: frees it")
	_, busy := l.ActiveOwner()
	assert.False(t, busy)
	assert.Zero(t, l.OwnerID())
	assert.False(t, release(), "already freed")
	require.NoError(t, l.Acquire(b), "another profile can take it now")

	// Held before (a retry of the same profile): the failed retry keeps it.
	now = now.Add(2 * laneGrace)
	first, err := l.AcquireForStart(a, "tv-a")
	require.NoError(t, err)
	retry, err := l.AcquireForStart(a, "tv-a")
	require.NoError(t, err)
	assert.False(t, retry(), "the lane was already held")
	assert.False(t, first(), "a newer acquisition renewed it")
	_, busy = l.ActiveOwner()
	assert.True(t, busy)

	// Taken since by another playback (the middleware's AcquireFor).
	now = now.Add(2 * laneGrace)
	release, err = l.AcquireForStart(a, "tv-a")
	require.NoError(t, err)
	require.NoError(t, l.AcquireFor(a, "phone-a"))
	assert.False(t, release())

	// Something plays through the server: not freed.
	now = now.Add(2 * laneGrace)
	release, err = l.AcquireForStart(a, "tv-a")
	require.NoError(t, err)
	active = true
	assert.False(t, release())
	assert.Equal(t, int64(1), l.OwnerID())

	// A refused start gets no release.
	release, err = l.AcquireForStart(b, "tv-b")
	assert.ErrorIs(t, err, ErrPlaybackBusy)
	assert.Nil(t, release)
}

// Fourth review of #376: the generation a start took comes from its own acquire, so a release
// waiting on it never mistakes a later renewal for its own.
func TestAcquireForStartGenReturnsItsOwnGeneration(t *testing.T) {
	l := NewPlaybackLane()
	a := &Profile{ID: 1, Name: "Ana"}
	_, gen, err := l.AcquireForStartGen(a, "laptop")
	require.NoError(t, err)
	require.Equal(t, gen, l.Generation())
	require.NoError(t, l.AcquireFor(a, "tv")) // renewed by another start
	require.NotEqual(t, gen, l.Generation())
	require.False(t, l.ReleaseIfIdle(a, gen), "not the first start's to free any more")
	require.True(t, l.ReleaseIfIdle(a, l.Generation()))
}
