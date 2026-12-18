package debridstream

import (
	"context"
	"seanime/internal/modules/catalog/contracts/anilist"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
)

// DirectStreams is what the stream start needs from the direct stream manager
// (infrastructure/directstream): the "opening" state of the client's player and handing it the
// debrid link of a stream played through the server ("nativeplayer").
type DirectStreams interface {
	BeginOpen(clientId string, step string, onCancel func()) bool
	IsOpenActive(clientId string) bool
	UpdateOpenStep(clientId string, step string) bool
	AbortOpen(clientId string, err error)
	CloseOpen(clientId string) bool
	PlayDebridStream(ctx context.Context, filepath string, opts PlayDebridStreamOptions) error
}

type PlayDebridStreamOptions struct {
	StreamUrl    string
	MediaId      int
	AnidbEpisode string // Anizip episode
	Media        *anilist.BaseAnime
	Torrent      *hibiketorrent.AnimeTorrent // Selected torrent
	FileId       string                      // File ID or index
	UserAgent    string
	ClientId     string
	AutoSelect   bool
	// OnFailed is the start's late-failure notifier (playback.StartFailedHook, #257): the player
	// calls it when it can't load the stream after PlayDebridStream returned (the file's content
	// type or playback info can't be read), and only while this stream is still the one it plays.
	// Server-side only: never serialized, never shown to plugins.
	OnFailed func() `json:"-"`
}
