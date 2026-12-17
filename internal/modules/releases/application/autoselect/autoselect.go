package autoselect

import (
	"context"
	"fmt"
	"path"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/anime"
	"seanime/internal/modules/catalog/contracts/platform"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	torrent_analyzer "seanime/internal/modules/releases/application/analyzer"
	itorrent "seanime/internal/torrents/torrent"
	"seanime/internal/util"
	"sync"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/rs/zerolog"
)

type SelectionMode string

const (
	SelectionModeTorrent SelectionMode = "torrent"
	SelectionModeDebrid  SelectionMode = "debrid"
)

var (
	ErrNoFileFound     = fmt.Errorf("no file found")
	ErrNoTorrentsFound = fmt.Errorf("no torrents found")
)

type (
	AutoSelect struct {
		logger            *zerolog.Logger
		torrentRepository *itorrent.Repository
		metadataProvider  *util.Ref[metadata_provider.Provider]
		platform          *util.Ref[platform.Platform]
		onEvent           func(string)
		onStatus          func(StreamAutoSelectStatusPayload)
		onStatusCtx       func(context.Context, StreamAutoSelectStatusPayload)
		statusMu          sync.Mutex
	}

	NewAutoSelectOptions struct {
		Logger            *zerolog.Logger
		TorrentRepository *itorrent.Repository
		MetadataProvider  *util.Ref[metadata_provider.Provider]
		Platform          *util.Ref[platform.Platform]
		OnEvent           func(string)
		OnStatus          func(StreamAutoSelectStatusPayload)
		// OnStatusCtx, when set, is used instead of OnStatus (Garceslab Anime:
		// the status of a direct debrid stream only goes to its client).
		OnStatusCtx func(context.Context, StreamAutoSelectStatusPayload)
	}

	Result struct {
		Torrent         *torrent.Torrent // For torrent client
		File            *torrent.File    // For torrent client
		AnalysisFile    *torrent_analyzer.File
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
)

func New(opts *NewAutoSelectOptions) *AutoSelect {
	return &AutoSelect{
		logger:            opts.Logger,
		torrentRepository: opts.TorrentRepository,
		metadataProvider:  opts.MetadataProvider,
		platform:          opts.Platform,
		onEvent:           opts.OnEvent,
		onStatus:          opts.OnStatus,
		onStatusCtx:       opts.OnStatusCtx,
	}
}

type TorrentClient interface {
	AddTorrent(ctx context.Context, magnet string) (*torrent.Torrent, error)
	RemoveTorrent(hash string) error
}

type DebridClient interface {
	GetTorrentInfo(opts debrid.GetTorrentInfoOptions) (*debrid.TorrentInfo, error)
}

type contextKey string

const statusKey contextKey = "autoselect-status"

const freshSearchKey contextKey = "autoselect-fresh-search"

// hintLanguagesKey holds the preferred subtitle languages whose release-name
// hints move a release up the ranking (Garceslab Anime, #54).
const hintLanguagesKey contextKey = "autoselect-hint-languages"

func (s *AutoSelect) updateStatus(ctx context.Context, status StreamAutoSelectStatusPayload) {
	if s.onStatusCtx != nil {
		s.onStatusCtx(ctx, status)
		return
	}
	if s.onStatus != nil {
		s.onStatus(status)
	}
}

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

func (s *AutoSelect) updateStep(ctx context.Context, step string, detail string) {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	if status, ok := ctx.Value(statusKey).(*StreamAutoSelectStatusPayload); ok {
		status.Step = step
		status.StepDetail = detail
		s.updateStatus(ctx, *status)
	}
}

func (s *AutoSelect) updateCandidates(ctx context.Context, list []AutoSelectCandidate) {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	if status, ok := ctx.Value(statusKey).(*StreamAutoSelectStatusPayload); ok {
		status.Candidates = list
		s.updateStatus(ctx, *status)
	}
}

func (s *AutoSelect) updateCandidateStatus(ctx context.Context, name string, statusStr string) {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	if status, ok := ctx.Value(statusKey).(*StreamAutoSelectStatusPayload); ok {
		for i, c := range status.Candidates {
			if c.Name == name {
				status.Candidates[i].Status = statusStr
				s.updateStatus(ctx, *status)
				break
			}
		}
	}
}

func (s *AutoSelect) completeStatus(ctx context.Context, selectedFile string) {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	if status, ok := ctx.Value(statusKey).(*StreamAutoSelectStatusPayload); ok {
		status.Step = "completed"
		status.StepDetail = "Best file selected!"
		status.SelectedFile = selectedFile
		s.updateStatus(ctx, *status)
	}
}

func (s *AutoSelect) FindBestTorrent(
	ctx context.Context,
	media *anilist.CompleteAnime,
	episodeNumber int,
	profile *anime.AutoSelectProfile,
	mode SelectionMode,
	postSearchSort func([]*hibiketorrent.AnimeTorrent) []*TorrentWithCacheStatus,
	torrentClient TorrentClient,
	debridClient debrid.Provider,
	options ...FindOption,
) (res *Result, err error) {

	var cfg findConfig
	for _, o := range options {
		if o != nil {
			o(&cfg)
		}
	}

	resolutions := []string{"1080p"}
	minSeeders := 0
	if profile != nil {
		if len(profile.Resolutions) > 0 {
			resolutions = profile.Resolutions
		}
		minSeeders = profile.MinSeeders
	}

	status := StreamAutoSelectStatusPayload{
		Active:      true,
		MediaTitle:  media.GetTitleSafe(),
		Episode:     episodeNumber,
		Resolutions: resolutions,
		MinSeeders:  minSeeders,
		Step:        "searching",
		StepDetail:  "Starting auto-select search...",
	}

	ctx = context.WithValue(ctx, statusKey, &status)
	s.updateStatus(ctx, status)
	if mode == SelectionModeDebrid && cfg.trackProbe != nil {
		// Garceslab Anime (#54): rank releases whose name hints at a preferred
		// subtitle language higher (language_hints.go).
		ctx = context.WithValue(ctx, hintLanguagesKey, cfg.trackProbe.Preference.Subtitles)
	}

	var timings StepTimings // Garceslab Anime: per-step durations (timings.go)
	ctx, timer := withStepTimer(ctx)
	stepStart := time.Now()

	defer func() {
		status.Active = false
		s.updateStatus(ctx, status)
	}()

	// 1. Search
	s.log("Searching for torrents")
	torrents, err := s.search(ctx, media, episodeNumber, profile)
	if err != nil {
		s.log(fmt.Sprintf("Search failed: %v", err))
		return nil, err
	}
	timings.Search = time.Since(stepStart)
	stepStart = time.Now()

	// 2. Filter & sort
	s.log("Filtering and sorting candidates")
	s.updateStep(ctx, "ranking", "Filtering and sorting candidates...")
	cached := map[string]bool{} // Garceslab Anime: cache status, for the subtitle-aware step
	if postSearchSort != nil {
		inner := postSearchSort
		postSearchSort = func(ts []*hibiketorrent.AnimeTorrent) []*TorrentWithCacheStatus {
			out := inner(ts)
			for _, t := range out {
				if t != nil && t.Torrent != nil && t.IsCached {
					cached[t.Torrent.InfoHash] = true
				}
			}
			return out
		}
	}
	torrents = s.filterAndSort(ctx, torrents, profile, postSearchSort)

	// Garceslab Anime: "is it the same work?" (identity.go). Releases of another work with the
	// same name (a live action) are dropped before anything else, and confirmed releases rank
	// above unknown ones, which rank above suspicious ones.
	idc := newIdentityCheck(newWorkRef(media, episodeNumber), func() map[int]bool {
		meta, _ := s.fetchEpisodeMetadata(media)
		return seasonSizesFrom(meta)
	})
	idc.franchise = func() (*franchise, error) { return s.loadFranchise(ctx, media) }
	idc.logger = s.logger
	idc.noteProvider(torrents)
	canProbe := mode == SelectionModeDebrid && cfg.trackProbe != nil && cfg.trackProbe.Linker != nil
	if canProbe {
		cfg.trackProbe.identity = idc
	}
	if len(torrents) > 0 {
		torrents = s.rankByIdentity(ctx, idc, torrents, cached, canProbe)
		if len(torrents) == 0 {
			s.logger.Warn().Msgf("autoselect: Every release found for %s is another work", media.GetTitleSafe())
			return nil, ErrOnlyOtherWorks
		}
	}
	timings.Rank = time.Since(stepStart)

	// 3. Select file (iterate top 3)
	s.log("Selecting best file from top candidates")
	s.updateStep(ctx, "analyzing", "Selecting best file from top candidates...")
	res, err = s.selectFile(ctx, media, episodeNumber, torrents, mode, torrentClient, debridClient)
	if err != nil {
		return nil, err
	}
	// The probe below resolves other candidates too; it is timed as a whole.
	timings.FileList = time.Duration(timer.fileList.Load())
	timings.Analyze = time.Duration(timer.analyze.Load())

	// 4. Garceslab Anime: prefer a cached release that has the profile's subtitle/dub language,
	// then make sure the pick is the requested work (identity.go). Both share the probe budget.
	if canProbe {
		stepStart = time.Now()
		o := cfg.trackProbe
		idc.deadline = stepStart.Add(durationOr(o.Budget, DefaultProbeBudget) + durationOr(o.ExtraBudget, DefaultProbeExtraBudget))
		res = s.preferTracks(ctx, media, episodeNumber, torrents, res, cached, o, debridClient)
		res, err = s.verifyPick(ctx, media, episodeNumber, torrents, res, cached, o, debridClient)
		timings.Probe = time.Since(stepStart)
		if err != nil {
			return nil, err
		}
	}

	if res != nil {
		res.Timings = timings
		fileName := ""
		if res.File != nil {
			fileName = res.File.DisplayPath()
		} else if res.DebridTorrent != nil {
			fileName = path.Base(res.DebridFileID) // Garceslab Anime: the ID is the file's path now (#43)
		} else if res.AnalysisFile != nil {
			fileName = res.AnalysisFile.GetPath()
		}
		s.completeStatus(ctx, fileName)
	}

	return res, nil
}

func (s *AutoSelect) log(msg string) {
	if s.onEvent != nil {
		s.onEvent(msg)
	}
}
