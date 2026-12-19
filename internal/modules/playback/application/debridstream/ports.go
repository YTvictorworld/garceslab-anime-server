package debridstream

import (
	"context"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/playback/domain"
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

// The stream start's separate jobs (plan §4.6 bis): reading the file list of a release in the
// account (it may take minutes), choosing the episode's file in a list (a quick rule) and asking
// for the final link. start_ports.go adapts the debrid provider to them.

// TorrentMetadata reads the file list of a torrent in the debrid account.
type TorrentMetadata interface {
	// AddedFiles reads it once: ready with its files, or pending while the service is still
	// fetching the release's metadata.
	AddedFiles(id string) (TorrentFiles, error)
}

// TorrentFiles is one read of TorrentMetadata.
type TorrentFiles struct {
	// Ready: Info has the release's files. Otherwise the service is still fetching them.
	Ready bool
	Info  *debrid.TorrentInfo
	// Progress is what the service tells about the download while the files are pending (not
	// Reported when it tells nothing: the stall cutoff can't apply then).
	Progress domain.DownloadSnapshot
}

// FilePicker chooses the episode's file in a release's file list. It never waits.
type FilePicker interface {
	PickFile(info *debrid.TorrentInfo, t *hibiketorrent.AnimeTorrent, media *anilist.CompleteAnime, episodeNumber int, fileIndex *int) (fileId, filepath string, err error)
}

// StreamLinkProvider asks the debrid service for the link of a file of a torrent in the account,
// sending the download progress it reports to progress meanwhile (TorBox answers only once the
// download ends).
type StreamLinkProvider interface {
	StreamLink(ctx context.Context, id, fileId string, progress chan debrid.TorrentItem) (string, error)
}
