package sqlite

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func touchEntries(s *Service) int {
	s.touchMu.Lock()
	defer s.touchMu.Unlock()
	return len(s.lastTouch)
}

func deviceRows(t *testing.T, s *Service) int {
	t.Helper()
	var n int
	require.NoError(t, s.db.Raw("SELECT COUNT(*) FROM profile_devices").Scan(&n).Error)
	return n
}

func lastSeen(t *testing.T, s *Service, clientID string) int64 {
	t.Helper()
	var v int64
	require.NoError(t, s.db.Raw("SELECT last_seen_at FROM profile_devices WHERE client_id = ?", clientID).Scan(&v).Error)
	return v
}

// #397: every web tab is a device of its own, so a client id per tab opened. The in-memory touch
// times grew with every client id ever seen; now they keep only the ones that still throttle.
func TestTheTouchTimesDontGrowWithEveryTab(t *testing.T) {
	s, clock := newTestService(t)
	ctx := context.Background()
	p, err := s.Create(ctx, CreateInput{Name: "Ana", AvatarID: avatar})
	require.NoError(t, err)

	for i := 0; i < 500; i++ {
		s.TouchDevice(ctx, fmt.Sprintf("browser~tab%d", i), p.ID, "web")
	}
	require.Equal(t, 500, touchEntries(s), "within the throttle window each one counts")

	// The tabs are gone; one device is still in use.
	clock.Advance(2 * deviceTouchGap)
	s.TouchDevice(ctx, "tv-1", p.ID, "")
	require.Equal(t, 1, touchEntries(s), "only the active device is left")

	// The throttle is unchanged for the active device: a touch within the gap writes nothing,
	// one after it writes again.
	before := lastSeen(t, s, "tv-1")
	clock.Advance(deviceTouchGap / 2)
	s.TouchDevice(ctx, "tv-1", p.ID, "")
	require.Equal(t, before, lastSeen(t, s, "tv-1"))
	clock.Advance(deviceTouchGap)
	s.TouchDevice(ctx, "tv-1", p.ID, "")
	require.Greater(t, lastSeen(t, s, "tv-1"), before)
}

// Logout dropped the bare client id from the touch times, but their keys also hold the profile:
// nothing was removed.
func TestLogoutForgetsTheDevicesTouchTimes(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	p, err := s.Create(ctx, CreateInput{Name: "Ana", AvatarID: avatar})
	require.NoError(t, err)
	_, err = s.Select(ctx, p.ID, "", "browser~tab1", "web")
	require.NoError(t, err)
	s.TouchDevice(ctx, "browser~tab2", p.ID, "web")
	require.Equal(t, 2, touchEntries(s))

	require.NoError(t, s.Logout(ctx, "browser~tab1"))
	require.Equal(t, 1, touchEntries(s), "the other tab keeps its own")
	require.Zero(t, s.DeviceProfile(ctx, "browser~tab1"))
	require.Equal(t, p.ID, s.DeviceProfile(ctx, "browser~tab2"))
}

// The rows of devices not seen for DeviceRetention go; the devices in use and their profile
// sessions are untouched.
func TestIdleDeviceRowsArePurged(t *testing.T) {
	s, clock := newTestService(t)
	ctx := context.Background()
	p, err := s.Create(ctx, CreateInput{Name: "Ana", AvatarID: avatar})
	require.NoError(t, err)

	for i := 0; i < 50; i++ {
		s.TouchDevice(ctx, fmt.Sprintf("browser~old%d", i), p.ID, "web")
	}
	clock.Advance(DeviceRetention + time.Hour)
	sess, err := s.Select(ctx, p.ID, "", "browser~active", "web")
	require.NoError(t, err)
	require.Equal(t, 51, deviceRows(t, s))

	n, err := s.PurgeIdleDevices(ctx, DeviceRetention)
	require.NoError(t, err)
	require.Equal(t, 50, n)
	require.Equal(t, 1, deviceRows(t, s))
	require.Equal(t, p.ID, s.DeviceProfile(ctx, "browser~active"))
	got, err := s.Resolve(ctx, sess.ProfileToken, "browser~active")
	require.NoError(t, err, "the active device's session still works")
	require.Equal(t, p.ID, got.ID)

	// A shorter retention never reaches a device whose profile session may still be valid.
	clock.Advance(MaxTokenTTL - time.Minute)
	n, err = s.PurgeIdleDevices(ctx, time.Minute)
	require.NoError(t, err)
	require.Zero(t, n)
	require.Equal(t, p.ID, s.DeviceProfile(ctx, "browser~active"))
}
