package debridstream

import (
	"context"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	matroska "seanime/internal/modules/playback/contracts/matroska"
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

// BrowserPlayer is what a browser's start (#100) needs besides DirectStreams: its player's
// loading state and the playlist of its playback session, without touching the stream the relay
// serves (ActiveClient: whose it is). The direct stream manager has it; a DirectStreams without
// it can't start browsers.
type BrowserPlayer interface {
	ActiveClient() (string, bool)
	ShowOpening(clientId string, step string)
	AbortOpening(clientId string, err error)
	WatchHLS(opts WatchHLSOptions) error
}

// WatchHLSOptions is a browser's playback session, handed to its player.
type WatchHLSOptions struct {
	ClientID     string
	SessionID    string
	PlayURL      string
	Media        *anilist.BaseAnime
	AnidbEpisode string
	Metadata     *matroska.Metadata
}

// BrowserSessions chooses how a browser plays a debrid stream (application/playbacksession).
type BrowserSessions interface {
	Choose(ctx context.Context, c BrowserChoice) (BrowserChosen, error)
	// End ends a session the player couldn't be given.
	End(sessionID, clientID string)
}

// BrowserChoice is a browser's start once its link is ready.
type BrowserChoice struct {
	ClientID        string
	ViewerSessionID string
	Link            string
	Profile         domain.ClientProfile
	Quality         string
	Network         string
	// AudioTrack is the audio track asked for (0: the file's default).
	AudioTrack int64
	// QualityByNetwork is the person's pick per place ("home", "away").
	QualityByNetwork map[string]string
	// OriginalStalled: the original stalled in the browser (StartStreamOptions.OriginalStalled).
	OriginalStalled bool
	AllowDirect     bool
	// OnQueue hears how many are ahead while the start waits for a conversion slot.
	OnQueue func(ahead int)
	// File is the release's file (its OCR tracks, #100 §5).
	File domain.OCRFile
}

// BrowserChosen is how it plays: directly, or through the session at PlayURL.
type BrowserChosen struct {
	Direct    bool
	SessionID string
	PlayURL   string
	Metadata  *matroska.Metadata
	// Reason is the decision's main reason, for the start's record.
	Reason string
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
