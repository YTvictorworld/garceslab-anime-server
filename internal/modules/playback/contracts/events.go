package playback

// Playback's events on the server's event bus (Garceslab Anime: automatic subtitle translation,
// docs/features/subtitle-translation-implementation.md). They never carry a stream link.

// StreamEvent is a debrid stream of a device being resolved or ready: which file of which
// release, for which episode, device and profile.
type StreamEvent struct {
	ClientID  string
	ProfileID int64
	Provider  string
	InfoHash  string
	FileID    string
	FilePath  string
	MediaID   int
	Episode   int
}

// StreamResolvingTopic: the auto-select started for a device (the translation server can load
// its model meanwhile). Only MediaID, Episode, ClientID and ProfileID are set.
const StreamResolvingTopic = "playback.stream-resolving"

// StreamReadyTopic: the device got its stream link.
const StreamReadyTopic = "playback.stream-ready"

// StreamStoppedEvent: a device stopped watching (it left the player, or its viewer session ended).
type StreamStoppedEvent struct {
	ClientID  string
	ProfileID int64
}

// StreamStoppedTopic carries StreamStoppedEvent.
const StreamStoppedTopic = "playback.stream-stopped"

// NextEpisodeEvent is "prepare the next episode" (#76) for a profile: the release chosen for
// episode Episode (File set), or the episode hasn't aired yet (NotAired).
type NextEpisodeEvent struct {
	ProfileID int64
	MediaID   int
	Episode   int
	NotAired  bool
	// Cached: the chosen release is cached in the debrid service.
	Cached   bool
	Provider string
	InfoHash string
	FileID   string
	FilePath string
}

// NextEpisodePreparedTopic carries NextEpisodeEvent.
const NextEpisodePreparedTopic = "playback.next-episode-prepared"

// OCRTrackReadyEvent: an OCR track of image subtitles is ready (#100 §5.4): Stream is the start
// that asked for it (its profile, device and file), Track the image track it reads.
type OCRTrackReadyEvent struct {
	Stream StreamEvent
	Track  int64
}

// OCRTrackReadyTopic: an OCR track became ready (the translation can use it now).
const OCRTrackReadyTopic = "playback.ocr-track-ready"
