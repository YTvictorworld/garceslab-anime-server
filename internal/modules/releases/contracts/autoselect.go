package releases

import (
	"context"
	"fmt"
	"time"

	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/anime"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"

	"github.com/anacrolix/torrent"
	"github.com/rs/zerolog"
)

// AutoSelect chooses the release (and its file) to play for an episode.
type AutoSelect interface {
	// FindBestTorrent searches the providers, ranks the releases with the profile and returns the
	// chosen one with its episode file. mode tells which of torrentClient and debridClient it uses.
	FindBestTorrent(
		ctx context.Context,
		media *anilist.CompleteAnime,
		episodeNumber int,
		profile *anime.AutoSelectProfile,
		mode SelectionMode,
		postSearchSort func([]*hibiketorrent.AnimeTorrent) []*TorrentWithCacheStatus,
		torrentClient TorrentClient,
		debridClient debrid.Provider,
		options ...FindOption,
	) (*Result, error)
	// Search returns the releases the providers find for an episode (cached searches allowed).
	Search(ctx context.Context, media *anilist.BaseAnime, episodeNumber int, profile *anime.AutoSelectProfile) ([]*hibiketorrent.AnimeTorrent, error)
	// SearchFresh is Search without the search cache.
	SearchFresh(ctx context.Context, media *anilist.BaseAnime, episodeNumber int, profile *anime.AutoSelectProfile) ([]*hibiketorrent.AnimeTorrent, error)
}

// AutoSelectOptions are what a user of an AutoSelect gives it; the module gives it the torrent
// search, the metadata and the AniList platform.
type AutoSelectOptions struct {
	Logger   *zerolog.Logger
	OnEvent  func(string)
	OnStatus func(StreamAutoSelectStatusPayload)
	// OnStatusCtx, when set, is used instead of OnStatus (Garceslab Anime: the status of a
	// direct debrid stream only goes to its client).
	OnStatusCtx func(context.Context, StreamAutoSelectStatusPayload)
}

type SelectionMode string

const (
	SelectionModeTorrent SelectionMode = "torrent"
	SelectionModeDebrid  SelectionMode = "debrid"
)

var (
	ErrNoFileFound     = fmt.Errorf("no file found")
	ErrNoTorrentsFound = fmt.Errorf("no torrents found")
)

// DefaultProbeTopN is how many cached candidates may have their MKV header read by default.
const DefaultProbeTopN = 4

type (
	Result struct {
		Torrent         *torrent.Torrent // For torrent client
		File            *torrent.File    // For torrent client
		AnalysisFile    AnalyzedFile
		DebridTorrent   *debrid.TorrentInfo         // For debrid
		DebridFileID    string                      // For debrid
		OriginalTorrent *hibiketorrent.AnimeTorrent // The original torrent object
		// Timings of the auto-select's steps (Garceslab Anime, set by FindBestTorrent).
		Timings StepTimings
		// Garceslab Anime (#54): set when this release isn't cached on the debrid
		// service and was picked for its subtitle language (the profile waits for
		// it). Fallback is the best instantly available release, to start when the
		// debrid service can't prepare this one in time; WaitLanguage names the
		// language ("Spanish") for status texts.
		Fallback     *Result
		WaitLanguage string
		// Garceslab Anime: set when the debrid service couldn't read this release's file
		// list before it is added (debrid.ErrFileListUnavailable). DebridTorrent then has
		// only its name and hash, DebridFileID is empty, and the stream start adds the
		// release and chooses the episode's file once the service has its metadata.
		FileListPending bool
	}

	StreamAutoSelectStatusPayload struct {
		Active       bool                  `json:"active"`
		MediaTitle   string                `json:"mediaTitle"`
		Episode      int                   `json:"episode"`
		Resolutions  []string              `json:"resolutions"`
		MinSeeders   int                   `json:"minSeeders"`
		Step         string                `json:"step"`       // "searching", "ranking", "analyzing", "probing" (Garceslab Anime: reading track languages), "completed"
		StepDetail   string                `json:"stepDetail"` // Description of the current action
		Candidates   []AutoSelectCandidate `json:"candidates"`
		SelectedFile string                `json:"selectedFile"`
	}

	AutoSelectCandidate struct {
		Name     string `json:"name"`
		Provider string `json:"provider"`
		Seeders  int    `json:"seeders"`
		Score    int    `json:"score"`
		Status   string `json:"status"` // "waiting", "analyzing", "skipped", "selected"
	}

	TorrentWithCacheStatus struct {
		Torrent  *hibiketorrent.AnimeTorrent
		IsCached bool
	}

	// StepTimings are the durations of an auto-select's steps (Garceslab Anime, issue #43: the
	// one-line timing log of a debrid stream start).
	StepTimings struct {
		Search   time.Duration // provider search
		Rank     time.Duration // filter and sort, including the debrid cache check
		FileList time.Duration // debrid file lists of the candidates (GetTorrentInfo)
		Analyze  time.Duration // matching the episode file in those lists
		Probe    time.Duration // subtitle-aware step (track probe), 0 when off
	}
)

type TorrentClient interface {
	AddTorrent(ctx context.Context, magnet string) (*torrent.Torrent, error)
	RemoveTorrent(hash string) error
}

// FindOption is an optional argument of FindBestTorrent.
type FindOption func(*FindOptions)

// FindOptions are the optional arguments of FindBestTorrent.
type FindOptions struct {
	TrackProbe *TrackProbeOptions
}

// WithTrackProbe enables the subtitle-aware step (debrid mode only).
func WithTrackProbe(o *TrackProbeOptions) FindOption {
	return func(c *FindOptions) { c.TrackProbe = o }
}

type contextKey string

const statusClientKey contextKey = "autoselect-status-client"

// WithStatusClient marks ctx as a search for one client (Garceslab Anime: a
// direct debrid stream), so OnStatusCtx can send the status to it only.
func WithStatusClient(ctx context.Context, clientId string) context.Context {
	return context.WithValue(ctx, statusClientKey, clientId)
}

// StatusClient returns the client set by WithStatusClient ("" if none).
func StatusClient(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(statusClientKey).(string)
	return id
}
