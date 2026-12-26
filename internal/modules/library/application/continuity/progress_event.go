package continuity

// Garceslab Anime: every watch history update publishes the profile's position in the episode on
// the server's event bus (library.EpisodeProgressEvent): "prepare the next episode" (#76) and the
// automatic subtitle translation listen to it.

import (
	"context"

	library "seanime/internal/modules/library/contracts"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/shared/eventbus"
)

// publishProgress publishes opts as the position of the profile in ctx (nothing without a bus, a
// profile, a media or an episode).
func (m *Manager) publishProgress(ctx context.Context, opts *UpdateWatchHistoryItemOptions) {
	if m.bus == nil || opts == nil || opts.MediaId <= 0 || opts.EpisodeNumber <= 0 {
		return
	}
	pid := profiles.IDFromContext(ctx)
	if pid <= 0 {
		return
	}
	eventbus.Publish(m.bus, eventbus.NewTopic[library.EpisodeProgressEvent](library.EpisodeProgressTopic), library.EpisodeProgressEvent{
		ProfileID: pid, MediaID: opts.MediaId, Episode: opts.EpisodeNumber, Position: opts.CurrentTime, Duration: opts.Duration,
	})
}
