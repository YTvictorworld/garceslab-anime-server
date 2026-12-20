package continuity

// Garceslab Anime (profiles-hook): the per-episode resume positions. The history above keeps one
// item per media (the last episode opened); the per-profile store also keeps one position per
// episode, which the TV reads to resume each episode where it was left (#51).

import "context"

// GetEpisodeProgressCtx returns the per-episode positions of the profile in ctx for each media in
// mediaIDs. It only reads: no hook runs and nothing is written. Every ID is a key of the answer,
// with an empty list when the media has no positions or the store keeps none (the upstream file
// cache storage).
func (m *Manager) GetEpisodeProgressCtx(ctx context.Context, mediaIDs []int) (EpisodeProgressByMedia, error) {
	ret := make(EpisodeProgressByMedia, len(mediaIDs))
	for _, id := range mediaIDs {
		ret[id] = []EpisodeProgress{}
	}
	if m == nil || len(mediaIDs) == 0 {
		return ret, nil
	}
	store, ok := m.currentStore().(EpisodeProgressStore)
	if !ok {
		return ret, nil
	}
	got, err := store.EpisodeProgressFor(ctx, mediaIDs)
	if err != nil {
		return nil, err
	}
	for _, id := range mediaIDs {
		if list := got[id]; len(list) > 0 {
			ret[id] = list
		}
	}
	return ret, nil
}
