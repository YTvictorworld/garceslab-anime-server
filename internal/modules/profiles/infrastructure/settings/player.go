package settings

import (
	"context"
	"encoding/json"
	settings "seanime/internal/modules/profiles/contracts/settings"
)

// PlayerPrefs returns the profile's player preferences (empty if none).
func (s *Store) PlayerPrefs(ctx context.Context, profileID int64) (*PlayerPrefs, error) {
	st, err := s.Get(ctx, profileID)
	if err != nil {
		return nil, err
	}
	return settings.ParsePlayerPrefs(st.Player)
}

// PatchPlayerPrefs applies a partial update to the profile's player
// preferences and returns the result. The other settings are kept.
func (s *Store) PatchPlayerPrefs(ctx context.Context, profileID int64, patch PlayerPrefsPatch) (*PlayerPrefs, error) {
	s.playerMu.Lock()
	defer s.playerMu.Unlock()
	st, err := s.Get(ctx, profileID)
	if err != nil {
		return nil, err
	}
	cur, err := settings.ParsePlayerPrefs(st.Player)
	if err != nil {
		// Unreadable old data: start again rather than lock the profile out.
		cur = &PlayerPrefs{}
	}
	next, err := patch.Apply(cur)
	if err != nil {
		return nil, err
	}
	next.UpdatedAt = s.now().Unix()
	data, err := json.Marshal(next)
	if err != nil {
		return nil, err
	}
	st.Player = data
	if err := s.Save(ctx, profileID, st); err != nil {
		return nil, err
	}
	return next, nil
}
