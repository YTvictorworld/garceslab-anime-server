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
	"seanime/internal/modules/extensions/contracts/hook"
	releases "seanime/internal/modules/releases/contracts"
	itorrent "seanime/internal/torrents/torrent"
	"seanime/internal/util"
	"sync"
	"time"

	"github.com/rs/zerolog"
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
		franchises        *FranchiseCache
		rules             *NameRules
		// hooks is the server's hook manager (S-18b (d)): the file analysis' hooks run on it.
		hooks hook.Manager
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
		// Franchises is the relations cache of the "same work?" check, shared between
		// auto-selects (nil: one of its own).
		Franchises *FranchiseCache
		// Rules read release and file names, shared between auto-selects (nil: its own).
		Rules *NameRules
		// HookManager is the server's hook manager (S-18b (d); nil: no plugin hears them, tests only).
		HookManager hook.Manager
	}
)

func New(opts *NewAutoSelectOptions) *AutoSelect {
	franchises := opts.Franchises
	if franchises == nil {
		franchises = NewFranchiseCache()
	}
	rules := opts.Rules
	if rules == nil {
		rules = NewNameRules(nil)
	}
	return &AutoSelect{
		franchises:        franchises,
		rules:             rules,
		logger:            opts.Logger,
		torrentRepository: opts.TorrentRepository,
		metadataProvider:  opts.MetadataProvider,
		platform:          opts.Platform,
		onEvent:           opts.OnEvent,
		onStatus:          opts.OnStatus,
		onStatusCtx:       opts.OnStatusCtx,
		hooks:             opts.HookManager,
	}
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
	options ...releases.FindOption,
) (*Result, error) {
	var opts releases.FindOptions
	for _, o := range options {
		if o != nil {
			o(&opts)
		}
	}
	var cfg findConfig
	if opts.TrackProbe != nil {
		cfg.trackProbe = newTrackProbeOptions(opts.TrackProbe)
	}
	return s.findBestTorrent(ctx, media, episodeNumber, profile, mode, postSearchSort, torrentClient, debridClient, cfg)
}

// findBestTorrent is FindBestTorrent with the options converted to the package's own (tests call
// it with options that have their test hooks set).
func (s *AutoSelect) findBestTorrent(
	ctx context.Context,
	media *anilist.CompleteAnime,
	episodeNumber int,
	profile *anime.AutoSelectProfile,
	mode SelectionMode,
	postSearchSort func([]*hibiketorrent.AnimeTorrent) []*TorrentWithCacheStatus,
	torrentClient TorrentClient,
	debridClient debrid.Provider,
	cfg findConfig,
) (res *Result, err error) {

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
	idc.rules = s.rules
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
