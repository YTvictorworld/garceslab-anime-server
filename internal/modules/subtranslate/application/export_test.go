package application

// SetTracksJoined sets the hook each asker calls once it shares a read of a file's tracks
// (before the service is used).
func SetTracksJoined(s *Service, f func()) { s.tracksJoined = f }
