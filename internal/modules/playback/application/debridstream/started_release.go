package debridstream

import (
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/playback/domain"
)

// Garceslab Anime (#100, plan §9.3 and §8.5): the release each client's last start played (a
// browser start, the link of a direct play, or the relay's stream; not a "none" start that only
// prepares).
// The browser's player starts the same episode again (another audio track, or a codec it failed
// on taken out of its profile) with "reuseRelease": the start then takes this release and file
// instead of running auto-select again, which could pick another release (whose audio tracks
// differ) for an auto-selected episode.

type startedRelease struct {
	mediaID  int
	episode  int
	torrent  *hibiketorrent.AnimeTorrent
	fileID   string
	provider string
}

// rememberRelease records the release and file a client's start plays.
func (s *StreamManager) rememberRelease(clientID string, mediaID, episode int, t *hibiketorrent.AnimeTorrent, fileID, provider string) {
	if clientID == "" || t == nil || fileID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started == nil {
		s.started = map[string]startedRelease{}
	}
	s.started[clientID] = startedRelease{mediaID: mediaID, episode: episode, torrent: t, fileID: fileID, provider: provider}
}

// PlayingFile is the file the client's last start plays (its OCR tracks during direct play,
// #100 §5: the browser's, and the TV's with the link).
func (s *StreamManager) PlayingFile(clientID string) (domain.OCRFile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.started[clientID]
	if !ok || r.torrent == nil {
		return domain.OCRFile{}, false
	}
	f := domain.OCRFile{Provider: r.provider, InfoHash: r.torrent.InfoHash, FileID: r.fileID}
	return f, f.Valid()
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

// PlayingFile is the file the client's last start plays (the stream start's record).
func (r *Repository) PlayingFile(clientID string) (domain.OCRFile, bool) {
	return r.streamManager.PlayingFile(clientID)
}
