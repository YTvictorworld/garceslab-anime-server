// Package manualtracking is the per-device manual progress tracking of the TV's direct play
// (Garceslab Anime phase 2): a client with a viewer session plays the media itself, so its
// tracking lives in its viewer session. Starting it takes a slot if the client has none
// (LANES_FULL when full), events go to that client only, and cancel and sync only touch the
// requesting client's session. Upstream kept one global tracking, so a second device's tracking
// cancelled the first one's; that global tracking is parked (internal/parked/mediaplayers).
//
// Refactor step S-15 (c) moved it here from internal/handlers/profiles_viewers.go unchanged.
package manualtracking

import (
	"context"
	"errors"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"
	"sync"
)

// Ports are what the tracking needs from outside the module.
type Ports struct {
	// Viewers returns the viewer sessions registry (nil without profiles: the routes are the
	// parked global tracking).
	Viewers func() sessions.Registry
	// AnimeCollection returns the requesting profile's anime collection.
	AnimeCollection func(ctx context.Context) (*anilist.AnimeCollection, error)
	// Platform returns the active AniList platform (the requesting profile's lists).
	Platform func() platform.Platform
	// RefreshCollection refreshes the requesting profile's anime collection.
	RefreshCollection func(ctx context.Context)
	// OnPlaying runs when a device starts playing an episode it tracks (it marks the entry as
	// watching).
	OnPlaying func(ctx context.Context, mediaID, episode int)
}

// Tracking is the per-device manual tracking.
type Tracking struct {
	ports Ports
	// tracked is the session each client last tracked, with its episode, until that tracking is
	// cancelled or synced: a cancel of it arriving after a newer start replaced the session must
	// not end the newer one (#376 review).
	mu      sync.Mutex
	tracked map[string]trackedSession
}

type trackedSession struct {
	id               string
	mediaID, episode int
}

// New builds the tracking on its ports.
func New(ports Ports) *Tracking { return &Tracking{ports: ports, tracked: map[string]trackedSession{}} }

// HasViewerSessions reports whether viewer sessions are on (profiles enabled).
func (t *Tracking) HasViewerSessions() bool {
	return t.viewers() != nil
}

func (t *Tracking) viewers() sessions.Registry {
	if t.ports.Viewers == nil {
		return nil
	}
	return t.ports.Viewers()
}

// Start starts the client's tracking of an episode; handled is false without viewer sessions.
// device names the client for "Now watching" when it has to take a slot.
func (t *Tracking) Start(ctx context.Context, clientID string, mediaID, episode int, device string) (bool, error) {
	viewers := t.viewers()
	if viewers == nil {
		return false, nil
	}
	if clientID == "" {
		return true, sessions.ErrNoClientID
	}
	tracking := sessions.ViewerTracking{MediaID: mediaID, EpisodeNumber: episode}
	if col, err := t.ports.AnimeCollection(ctx); err == nil && col != nil {
		if entry, found := col.GetListEntryFromAnimeId(mediaID); found && entry.GetMedia() != nil {
			tracking.MediaTitle = entry.GetMedia().GetPreferredTitle()
			tracking.TotalEpisodes = entry.GetMedia().GetTotalEpisodeCount()
			if entry.GetProgress() != nil {
				tracking.CurrentProgress = *entry.GetProgress()
			}
		}
	}
	if tracking.MediaTitle == "" {
		media, err := t.ports.Platform().GetAnime(ctx, mediaID)
		if err != nil || media == nil {
			return true, errors.New("media not found")
		}
		tracking.MediaTitle = media.GetPreferredTitle()
		tracking.TotalEpisodes = media.GetTotalEpisodeCount()
	}

	if _, ok := viewers.Get(clientID); !ok {
		req := sessions.AcquireRequest{ClientID: clientID, MediaID: mediaID, Episode: episode, Device: device}
		if p := profiles.FromContext(ctx); p != nil {
			req.ProfileID, req.ProfileName = p.ID, p.Name
		}
		if _, err := viewers.Acquire(req); err != nil {
			return true, err
		}
	}
	snap, ok := viewers.StartTracking(clientID, tracking)
	if !ok {
		return true, errors.New("the viewer session ended")
	}
	t.mu.Lock()
	t.tracked[clientID] = trackedSession{id: snap.ID, mediaID: mediaID, episode: episode}
	t.mu.Unlock()
	t.ports.OnPlaying(ctx, mediaID, episode)
	return true, nil
}

// Cancel ends the client's session; false without viewer sessions. A cancel without an episode
// only ends a session that is already playing: a session still being prepared belongs to the next
// episode. A cancel of the episode the client last tracked, when that tracked session was replaced
// by a newer start (the same episode started again, e.g. the TV handing it to the server's
// converter), belongs to the replaced session: it leaves the newer start alone (#376 review: it
// ended that start's session and cancelled the start). Leaving the player while a start loads,
// without an earlier tracking of that episode, still ends its session.
func (t *Tracking) Cancel(clientID string, mediaID, episode int) bool {
	viewers := t.viewers()
	if viewers == nil {
		return false
	}
	t.mu.Lock()
	prev, hadTracked := t.tracked[clientID]
	delete(t.tracked, clientID)
	t.mu.Unlock()
	sess, ok := viewers.Get(clientID)
	if !ok {
		return true
	}
	if mediaID <= 0 && sess.State != sessions.StatePlaying {
		return true
	}
	// Only when the current session replaced exactly the tracked one: if that one ended for
	// another reason (idle, disconnected, stopped from Settings) and the device started again
	// later, leaving while that start loads still frees its slot (#376 review).
	if hadTracked && sess.ReplacedID != "" && sess.ReplacedID == prev.id && sess.State != sessions.StatePlaying &&
		prev.mediaID == mediaID && (episode <= 0 || prev.episode == episode) {
		return true // the late cancel of the tracking a newer start replaced
	}
	viewers.Release(clientID, mediaID, episode, sessions.ReasonStopped)
	return true
}

// Sync saves the tracked episode as watched for the requesting profile, then ends the tracking
// (like upstream). handled is false without viewer sessions or when the client tracks nothing.
func (t *Tracking) Sync(ctx context.Context, clientID string) (int, bool, error) {
	viewers := t.viewers()
	if viewers == nil {
		return 0, false, nil
	}
	tr, ok := viewers.Tracking(clientID)
	if !ok {
		return 0, false, nil // maybe a relayed playback: upstream
	}
	total := tr.TotalEpisodes
	if err := t.ports.Platform().UpdateEntryProgress(ctx, tr.MediaID, tr.EpisodeNumber, &total); err != nil {
		return 0, true, err
	}
	t.ports.RefreshCollection(ctx)
	t.mu.Lock()
	delete(t.tracked, clientID)
	t.mu.Unlock()
	viewers.Release(clientID, tr.MediaID, tr.EpisodeNumber, sessions.ReasonStopped)
	return tr.MediaID, true, nil
}
