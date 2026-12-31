package settings

import (
	"context"
	"encoding/json"
	settings "seanime/internal/modules/profiles/contracts/settings"
)

// PlayerPrefs returns the profile's player preferences (empty if none), with the shared section
// resolved: the settings the TV and the web share, taken from the device sections when the profile
// saved them before the shared section existed (#393). Reading never writes; the next patch stores
// the resolved values.
func (s *Store) PlayerPrefs(ctx context.Context, profileID int64) (*PlayerPrefs, error) {
	st, err := s.Get(ctx, profileID)
	if err != nil {
		return nil, err
	}
	prefs, err := settings.ParsePlayerPrefs(st.Player)
	if err != nil {
		return nil, err
	}
	return prefs.Resolved(), nil
}

// PatchPlayerPrefs applies a partial update to the profile's player
// preferences and returns the result. The other settings are kept.
func (s *Store) PatchPlayerPrefs(ctx context.Context, profileID int64, patch PlayerPrefsPatch) (*PlayerPrefs, error) {
	// The same lock as Update: a player patch and a settings patch of one profile at the same
	// time both rewrite the whole row, so one of them was lost (#101).
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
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
	// The answer is what a read returns (the TV section with the shared values copied in).
	return next.Resolved(), nil
}
