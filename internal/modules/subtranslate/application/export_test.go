package application

// SetTracksHooks sets the hooks each asker calls once it shares a read of a file's tracks, and
// each shared read calls (before the service is used).
func SetTracksHooks(s *Service, joined, read func()) { s.tracksJoined, s.tracksRead = joined, read }
