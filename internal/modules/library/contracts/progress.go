// Package contracts is what other code may use of the library module (refactor step S-17c): the
// Progress interface here, the watch history in contracts/continuity and its export rows in
// contracts/history.
package contracts

import "context"

// Progress writes how far a profile got in an anime to its list: the episode just watched becomes
// the list entry's progress (and its status follows the list's rules: watching, completed,
// rewatching).
type Progress interface {
	// UpdateEpisodeProgress sets the progress of mediaID to progress. totalEpisodes is the anime's
	// episode count when known (it can complete the entry). The profile is the one in ctx, or the
	// owner of the playback when ctx has none.
	UpdateEpisodeProgress(ctx context.Context, mediaID int, progress int, totalEpisodes *int) error
}
