// Package preparenext is "prepare the next episode" (Garceslab Anime, #76, plan Addendum 6):
// while a profile watches episode N, at half of it the release of N+1 is chosen once with the
// profile's auto-select rules (no stream), kept per profile, added to the debrid service at ~85 %
// (cached or not; refused for lack of room: dropped quietly), and then announced on the bus
// (playback.NextEpisodeEvent: the subtitle translation prepares that file; a NotAired event
// registers the airing queue). When
// the profile starts N+1 with auto-select, the stream start takes the kept choice instead of
// searching again (Take). Everything here fails silently: the normal start still works.
package preparenext

import (
	"context"
	"time"

	playback "seanime/internal/modules/playback/contracts"
)

// Pick is a release chosen ahead for an episode.
type Pick struct {
	Found      bool
	Cached     bool
	ProviderID string
	InfoHash   string
	FileID     string
	FilePath   string
	// Release is what the stream start needs to start it later (opaque here: the debrid
	// stream's chosen torrent).
	Release any
}

// Finder runs the auto-select of an episode for the profile in ctx without starting a stream.
type Finder interface {
	PickRelease(ctx context.Context, mediaID, episode int) (Pick, error)
}

// Adder adds a chosen release to the debrid service (it starts downloading there).
type Adder interface {
	AddRelease(ctx context.Context, pick Pick) error
}

// Catalog says whether the episode after episode is out (domain.NextEpisodeOf on the anime's
// data).
type Catalog interface {
	NextEpisode(ctx context.Context, mediaID, episode int) (total, nextAiring int, err error)
}

// Settings are the profile's switches and release settings.
type Settings interface {
	// Enabled reports whether the profile prepares the next episode (nil port: on).
	Enabled(ctx context.Context, profileID int64) bool
	// Key sums up the release and language settings of the profile in ctx: a choice made with
	// other settings is not used.
	Key(ctx context.Context) string
}

// Clock is the time source (a fake in tests).
type Clock interface {
	Now() time.Time
}

// Publisher announces a preparation (the bus).
type Publisher func(playback.NextEpisodeEvent)

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }
