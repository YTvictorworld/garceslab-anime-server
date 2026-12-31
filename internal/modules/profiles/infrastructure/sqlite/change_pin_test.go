package sqlite

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// #101: a profile's own PIN change needs the current PIN, or a session the device opened with the
// PIN less than ten minutes ago (the TV's edit screen asks for the PIN to open the profile).
func TestChangePinNeedsTheCurrentPinOrARecentPinSession(t *testing.T) {
	s, clock := newTestService(t)
	ctx := context.Background()
	p, err := s.Create(ctx, CreateInput{Name: "Ana", AvatarID: avatar, Pin: new("1234")})
	require.NoError(t, err)

	// No current PIN, no session opened with it: refused.
	assert.ErrorIs(t, s.ChangePin(ctx, p.ID, ChangePinInput{NewPin: new("5678"), ClientID: "tv-1"}), ErrPinRequired)
	// A wrong current PIN: refused, and counted towards the lock.
	assert.ErrorIs(t, s.ChangePin(ctx, p.ID, ChangePinInput{NewPin: new("5678"), CurrentPin: "0000", ClientID: "web-1"}), ErrWrongPin)
	got, err := s.Get(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, got.PinFailed)
	// The right one: changed.
	require.NoError(t, s.ChangePin(ctx, p.ID, ChangePinInput{NewPin: new("5678"), CurrentPin: "1234", ClientID: "web-1"}))
	_, err = s.Select(ctx, p.ID, "5678", "web-1", "web")
	require.NoError(t, err)

	// The TV flow: it enters the profile with the PIN, then changes it without sending it.
	_, err = s.Select(ctx, p.ID, "5678", "tv-1", "tv")
	require.NoError(t, err)
	clock.Advance(9 * time.Minute)
	require.NoError(t, s.ChangePin(ctx, p.ID, ChangePinInput{NewPin: new("2468"), ClientID: "tv-1"}))
	// The change closed the sessions: that entry doesn't count any more.
	assert.ErrorIs(t, s.ChangePin(ctx, p.ID, ChangePinInput{NewPin: new("1357"), ClientID: "tv-1"}), ErrPinRequired)

	// Only for the device that entered with the PIN, and only for ten minutes.
	_, err = s.Select(ctx, p.ID, "2468", "tv-1", "tv")
	require.NoError(t, err)
	assert.ErrorIs(t, s.ChangePin(ctx, p.ID, ChangePinInput{NewPin: new("1357"), ClientID: "tv-2"}), ErrPinRequired)
	clock.Advance(RecentPinSession)
	assert.ErrorIs(t, s.ChangePin(ctx, p.ID, ChangePinInput{NewPin: new("1357"), ClientID: "tv-1"}), ErrPinRequired, "a stale session")

	// Removing the PIN follows the same rule.
	require.NoError(t, s.ChangePin(ctx, p.ID, ChangePinInput{NewPin: nil, CurrentPin: "2468", ClientID: "web-1"}))
	got, err = s.Get(ctx, p.ID)
	require.NoError(t, err)
	assert.False(t, got.HasPin)

	// A profile without a PIN sets one without anything else.
	require.NoError(t, s.ChangePin(ctx, p.ID, ChangePinInput{NewPin: new("4321"), ClientID: "web-1"}))
	assert.ErrorIs(t, s.ChangePin(ctx, p.ID, ChangePinInput{NewPin: new("12"), CurrentPin: "4321"}), ErrInvalidPin)
}

// A profile entered without a PIN (it had none) leaves no recent PIN session behind.
func TestChangePinSessionWithoutPinDoesntCount(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	p, err := s.Create(ctx, CreateInput{Name: "Ana", AvatarID: avatar})
	require.NoError(t, err)
	_, err = s.Select(ctx, p.ID, "", "tv-1", "tv")
	require.NoError(t, err)
	// Someone else sets a PIN (removing is the only way, so here the service directly).
	require.NoError(t, s.SetPin(ctx, p.ID, new("1234")))
	assert.ErrorIs(t, s.ChangePin(ctx, p.ID, ChangePinInput{NewPin: new("5678"), ClientID: "tv-1"}), ErrPinRequired)
}

// The recent PIN sessions are read and written by concurrent requests (go test -race).
func TestChangePinRecentSessionsRace(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	p, err := s.Create(ctx, CreateInput{Name: "Ana", AvatarID: avatar, Pin: new("1234")})
	require.NoError(t, err)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = s.Select(ctx, p.ID, "1234", "c"+string(rune('a'+i)), "tv")
		}()
		go func() {
			defer wg.Done()
			_ = s.recentPinSession("c"+string(rune('a'+i)), p.ID)
			s.forgetPinSessions(p.ID + 1)
		}()
	}
	wg.Wait()
}
