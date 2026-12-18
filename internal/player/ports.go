package player

// The player port (refactor step S-15 (c)): what legacy code (core, the handlers, plugins, torrent
// streaming, the playlist, the transcoder) uses of the playback module's players, which are its
// infrastructure adapters (internal/modules/playback/infrastructure/{directstream,videocore,
// mediacore,nativeplayer}). It lives here, next to the player types, because those types hold
// local files and library entries, which no module contract can carry yet; it moves into the
// module's contracts with them.

import (
	"context"
	"net/http"
	"seanime/internal/database/models"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/releases/localfile"

	"github.com/anacrolix/torrent"
	"github.com/labstack/echo/v4"
)

// DirectStreams is the direct stream manager: it opens a stream for one client's player (video
// core or native player) and serves its bytes, attachments and subtitles.
type DirectStreams interface {
	PlayLocalFile(ctx context.Context, opts PlayLocalFileOptions) error
	PlayUrlStream(ctx context.Context, opts PlayUrlStreamOptions) error
	PlayTorrentStream(ctx context.Context, opts PlayTorrentStreamOptions) (chan struct{}, error)
	// BeginOpen shows the client's player as opening (onCancel runs when it is closed); false if
	// another opening wins.
	BeginOpen(clientId string, step string, onCancel func()) bool
	IsOpenActive(clientId string) bool
	UpdateOpenStep(clientId string, step string) bool
	AbortOpen(clientId string, err error)
	CloseOpen(clientId string) bool
	GetCurrentPlaybackIdentity() (playbackID string, clientID string, ok bool)
	GetHMACTokenQueryParam(endpoint string, symbol string) string
	SetAnimeCollection(ac *anilist.AnimeCollection)
	SetSettings(s *DirectStreamSettings)
	// ServeEchoStream serves the current stream's bytes (Range requests).
	ServeEchoStream() http.Handler
	ServeEchoAttachments(c echo.Context) error
}

// Coordinator is the media core: the one active playback session of a player, its state, its
// events and the commands sent to it.
type Coordinator interface {
	GetSession() (SessionKey, bool)
	GetActiveSession() (SessionKey, bool)
	GetActivePlaybackState() (PlaybackState, bool)
	GetActivePlaybackInfo() (*PlaybackInfo, bool)
	GetActivePlaybackStatus() (PlaybackStatus, bool)
	PullStatus() (PlaybackStatus, bool)
	GetPlaylist() (*PlaylistState, bool)
	Execute(session SessionKey, cmd Command) error
	Terminate(session SessionKey)
	SetSkipData(data *SkipData)
	GetSkipData() (*SkipData, bool)
	ClearSkipData()
	// RegisterEventCallback calls callback for every event until it returns false or the returned
	// function is called.
	RegisterEventCallback(callback func(Event) bool) func()
	Subscribe(id string) Subscriber
	Unsubscribe(id string)
	SetSettings(settings *models.Settings)
}

// Subscriber receives the media core's events.
type Subscriber interface {
	Events() <-chan Event
	GetID() string
}

// VideoCore is the web and TV player's server side ("videocore" websocket events).
type VideoCore interface {
	ConvertSubsTo(content string, from int, to int) (string, error)
	FetchAndConvertSubsTo(url string, to int) (string, error)
	// InSightCharacterInfo returns a character's details for the InSight panel
	// (videocore.InSightCharacterDetails).
	InSightCharacterInfo(malId int) (any, error)
	SetSettings(settings *models.Settings)
}

// DirectStreamSettings are the direct streams' settings.
type DirectStreamSettings struct {
	AutoPlayNextEpisode bool
	AutoUpdateProgress  bool
}

type PlayLocalFileOptions struct {
	ClientId   string
	Path       string
	LocalFiles []*localfile.LocalFile
}

type PlayUrlStreamOptions struct {
	StreamUrl    string
	AnidbEpisode string
	Media        *anilist.BaseAnime
	ClientId     string
}

type PlayTorrentStreamOptions struct {
	ClientId      string
	EpisodeNumber int
	AnidbEpisode  string
	Media         *anilist.BaseAnime
	Torrent       *torrent.Torrent
	File          *torrent.File
	DownloadDir   string
	OnTerminate   func()
}
