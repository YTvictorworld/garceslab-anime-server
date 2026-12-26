package debridstream

import (
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
)

// Garceslab Anime (#100, plan §9.3 and §8.5): the release each client's last browser start played.
// The browser's player starts the same episode again (another audio track, or a codec it failed
// on taken out of its profile) with "reuseRelease": the start then takes this release and file
// instead of running auto-select again, which could pick another release (whose audio tracks
// differ) for an auto-selected episode.

type startedRelease struct {
	mediaID int
	episode int
	torrent *hibiketorrent.AnimeTorrent
	fileID  string
}

// rememberRelease records the release and file a client's start plays.
func (s *StreamManager) rememberRelease(clientID string, mediaID, episode int, t *hibiketorrent.AnimeTorrent, fileID string) {
	if clientID == "" || t == nil || fileID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started == nil {
		s.started = map[string]startedRelease{}
	}
	s.started[clientID] = startedRelease{mediaID: mediaID, episode: episode, torrent: t, fileID: fileID}
}

// reuseRelease turns a "start again" into a start of the release the client is playing: the
// same episode's recorded release and file, no auto-select. It reports false (and leaves the
// options alone) when nothing is recorded for that episode (the server restarted, another episode).
func (s *StreamManager) reuseRelease(opts *StartStreamOptions) bool {
	if !opts.ReuseRelease {
		return false
	}
	s.mu.Lock()
	r, ok := s.started[opts.ClientId]
	s.mu.Unlock()
	if !ok || r.mediaID != opts.MediaId || r.episode != opts.EpisodeNumber {
		return false
	}
	opts.AutoSelect = false
	opts.Torrent = r.torrent
	opts.FileId = r.fileID
	opts.FileIndex = nil
	return true
}
