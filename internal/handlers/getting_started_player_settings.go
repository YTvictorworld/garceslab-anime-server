package handlers

import "seanime/internal/database/db"

// The first setup (HandleGettingStarted) turns on torrent streaming and transcoding, when chosen,
// in goroutines while the modules refresh reads the same settings. The value Get...Settings returns
// is cached and shared by every reader, so these functions save a changed copy: changing it in
// place was a data race (#205, the same as #201 for the debrid settings).

// enableTorrentStreamingFromGettingStarted turns on torrent streaming (and shows its streams in the
// library), if the torrent streaming settings exist (startup creates them).
func enableTorrentStreamingFromGettingStarted(database *db.Database) {
	prev, found := database.GetTorrentstreamSettings()
	if found {
		next := *prev
		next.Enabled = true
		next.IncludeInLibrary = true
		_, _ = database.UpsertTorrentstreamSettings(&next)
	}
}

// enableTranscodingFromGettingStarted turns on transcoding, if the mediastream settings exist
// (startup creates them).
func enableTranscodingFromGettingStarted(database *db.Database) {
	prev, found := database.GetMediastreamSettings()
	if found {
		next := *prev
		next.TranscodeEnabled = true
		_, _ = database.UpsertMediastreamSettings(&next)
	}
}
