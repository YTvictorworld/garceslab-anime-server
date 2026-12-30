package sqlite

// Garceslab Anime (#397): the device records don't grow forever.
//
// Each browser tab of the web app is now a device of its own (its own client id), so a client id
// is made for every tab opened, where before there was one per browser. Two records were kept per
// client id and never shrank: the profile_devices row (which profile the device used last, for
// event routing) and lastTouch, the in-memory time of its last row write (which only throttles
// those writes). Now:
//
//   - lastTouch keeps an entry only while it throttles: an entry older than deviceTouchGap is
//     swept (at most once per gap, while touching), so the map holds the devices active in the
//     last minute or two. A device that is still active writes its row again and gets a new entry,
//     exactly as when its throttle ends.
//   - The rows of devices not seen for DeviceRetention are deleted by the purge loop. A device in
//     use touches its row at least every minute of requests, and a profile session lasts at most
//     MaxTokenTTL (24 h), so such a row belongs to no session: no viewer slot, lane, websocket tag
//     or "same profile on another device" rule reads it (those live in memory, per session). A
//     device that comes back after that picks its profile again and writes its row anew.
//
// No migration: the table is unchanged; the first purge (at start) removes the old rows.

import (
	"context"
	"strings"
	"time"
)

// DeviceRetention is how long a device's row is kept after it was last seen.
const DeviceRetention = 30 * 24 * time.Hour

// PurgeIdleDevices deletes the device rows not seen for retention. Returns how many it deleted.
func (s *Service) PurgeIdleDevices(ctx context.Context, retention time.Duration) (int, error) {
	if retention < MaxTokenTTL {
		retention = MaxTokenTTL // never a device whose profile session may still be valid
	}
	cutoff := s.now().Add(-retention).Unix()
	res := s.db.WithContext(ctx).Exec("DELETE FROM profile_devices WHERE last_seen_at < ?", cutoff)
	if res.Error != nil {
		return 0, res.Error
	}
	if res.RowsAffected > 0 {
		s.logger.Debug().Int64("devices", res.RowsAffected).Msg("profiles: Purged idle devices")
	}
	return int(res.RowsAffected), nil
}

// sweepTouchesLocked drops the lastTouch entries that no longer throttle anything (older than
// deviceTouchGap), at most once per gap. s.touchMu must be held.
func (s *Service) sweepTouchesLocked(now time.Time) {
	if now.Sub(s.lastSweep) < deviceTouchGap {
		return
	}
	s.lastSweep = now
	for key, last := range s.lastTouch {
		if now.Sub(last) >= deviceTouchGap {
			delete(s.lastTouch, key)
		}
	}
}

// forgetTouchesOf drops every lastTouch entry of clientID (its keys are clientID + "\x00" +
// profile id; deleting the bare client id, as Logout did, removed nothing).
func (s *Service) forgetTouchesOf(clientID string) {
	prefix := clientID + "\x00"
	s.touchMu.Lock()
	defer s.touchMu.Unlock()
	for key := range s.lastTouch {
		if strings.HasPrefix(key, prefix) {
			delete(s.lastTouch, key)
		}
	}
}
