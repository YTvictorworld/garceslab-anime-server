package contracts

// EpisodeProgressEvent is a profile's position in an episode, from the continuity updates the
// players send (every ~15 s on the TV). Garceslab Anime: the trigger of "prepare the next
// episode" and of the subtitle translation's viewer positions.
type EpisodeProgressEvent struct {
	ProfileID int64
	MediaID   int
	Episode   int
	// Position and Duration in seconds.
	Position float64
	Duration float64
}

// EpisodeProgressTopic carries EpisodeProgressEvent (state: a subscriber may keep only the latest).
const EpisodeProgressTopic = "library.episode-progress"
