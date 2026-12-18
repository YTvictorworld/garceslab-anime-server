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
}
