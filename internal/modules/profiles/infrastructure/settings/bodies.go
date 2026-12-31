package settings

// Garceslab Anime (#101): the global settings routes (the app settings, the debrid and the torrent
// streaming settings) still take a full body with the viewer settings in it. Saved by a profile,
// those fields go to the profile and the global values stay; without a profile they may not
// change at all, because the global values are the server's defaults and a viewer never writes
// them.

import (
	"context"
	"seanime/internal/database/models"
	profiles "seanime/internal/modules/profiles/contracts"
)

// ApplySettingsBody takes the per-profile fields out of a full app settings body (next): with a
// profile (profileID > 0) they go to the profile and next gets prev's values back; without one,
// next may not change them (profiles.ErrProfileRequired).
func (s *Store) ApplySettingsBody(ctx context.Context, profileID int64, prev, next *models.Settings) error {
	if profileID <= 0 {
		if ViewerFieldsChanged(prev, next) {
			return profiles.ErrProfileRequired
		}
		return nil
	}
	_, err := s.Update(ctx, profileID, func(cur *ProfileSettings) error {
		*cur = *Split(prev, next, cur)
		return nil
	})
	return err
}

// ApplyDebridBody is ApplySettingsBody for a debrid settings body.
func (s *Store) ApplyDebridBody(ctx context.Context, profileID int64, prev, next *models.DebridSettings) error {
	if profileID <= 0 {
		if DebridViewerFieldsChanged(prev, next) {
			return profiles.ErrProfileRequired
		}
		return nil
	}
	_, err := s.Update(ctx, profileID, func(cur *ProfileSettings) error {
		*cur = *SplitDebrid(prev, next, cur)
		return nil
	})
	return err
}

// ApplyTorrentstreamBody is ApplySettingsBody for a torrent streaming settings body.
func (s *Store) ApplyTorrentstreamBody(ctx context.Context, profileID int64, prev, next *models.TorrentstreamSettings) error {
	if profileID <= 0 {
		if TorrentstreamViewerFieldsChanged(prev, next) {
			return profiles.ErrProfileRequired
		}
		return nil
	}
	_, err := s.Update(ctx, profileID, func(cur *ProfileSettings) error {
		*cur = *SplitTorrentstream(prev, next, cur)
		return nil
	})
	return err
}
