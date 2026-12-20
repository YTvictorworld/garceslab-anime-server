package autoselect

import (
	"context"
	"fmt"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	extension "seanime/internal/modules/extensions/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	torrentanalyzer "seanime/internal/modules/releases/application/analyzer"
	"seanime/internal/shared/logging"
	"seanime/internal/util"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/samber/lo"
)

const (
	MaxTorrentCandidatesToCheck = 3
	MaxAnalyzedTorrents         = 3
)

func (s *AutoSelect) selectFile(
	ctx context.Context,
	media *anilist.CompleteAnime,
	episodeNumber int,
	torrents []*hibiketorrent.AnimeTorrent,
	mode SelectionMode,
	torrentClient TorrentClient,
	debridClient debrid.Provider,
) (*Result, error) {
	// Go through the top torrents
	limit := MaxTorrentCandidatesToCheck
	if len(torrents) < limit {
		limit = len(torrents)
	}

	analyzedCount := 0

	for i := 0; i < limit; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		t := torrents[i]

		if analyzedCount >= MaxAnalyzedTorrents {
			break
		}

		s.logger.Debug().Msgf("autoselect: Checking torrent candidate: %s", t.Name)
		s.log(fmt.Sprintf("Checking torrent candidate: %s", t.Name))
		s.updateCandidateStatus(ctx, t.Name, "analyzing")

		providerExt, ok := s.torrentRepository.GetAnimeProviderExtension(t.Provider)
		if !ok {
			s.logger.Warn().Str("provider", t.Provider).Msg("autoselect: Provider not found")
			s.updateCandidateStatus(ctx, t.Name, "skipped")
			continue
		}

		var res *Result
		var err error

		switch mode {
		case SelectionModeDebrid:
			if debridClient != nil {
				res, err = s.selectFileFromDebrid(ctx, media, episodeNumber, t, providerExt, debridClient)
			} else {
				s.logger.Error().Msg("autoselect: Debrid client is nil but mode is Debrid")
				s.updateCandidateStatus(ctx, t.Name, "skipped")
				continue
			}
		case SelectionModeTorrent:
			if torrentClient != nil {
				res, err = s.selectFileFromTorrentClient(ctx, media, episodeNumber, t, providerExt, torrentClient)
			} else {
				s.logger.Error().Msg("autoselect: Torrent client is nil but mode is Torrent")
				s.updateCandidateStatus(ctx, t.Name, "skipped")
				continue
			}
		}

		if err == nil && res != nil {
			s.updateCandidateStatus(ctx, t.Name, "selected")
			return res, nil
		}

		if err != nil {
			s.logger.Warn().Err(err).Msgf("autoselect: Could not select file for %s", t.Name)
		}
		s.updateCandidateStatus(ctx, t.Name, "skipped")

		// Count the analysis attempt if we actually tried
		analyzedCount++
	}

	return nil, ErrNoFileFound
}

func (s *AutoSelect) selectFileFromTorrentClient(
	ctx context.Context,
	media *anilist.CompleteAnime,
	episodeNumber int,
	t *hibiketorrent.AnimeTorrent,
	providerExt extension.AnimeTorrentProviderExtension,
	client TorrentClient,
) (res *Result, err error) {
	defer util.HandlePanicInModuleWithError("autoselect/selectFileFromTorrentClient", &err)

	s.logger.Trace().Msgf("autoselect: Getting torrent magnet")
	magnet, err := providerExt.GetProvider().GetTorrentMagnetLink(t)
	if err != nil {
		// Garceslab Anime: name the release, not the provider's link (it can hold private config, #79).
		// #278: the plugin's error can quote its tracker's download URL, with the passkey.
		s.logger.Warn().Err(logging.RedactError(err)).Msgf("autoselect: Error scraping magnet link for %q", t.Name)
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	s.logger.Debug().Msgf("autoselect: Adding torrent %q from magnet", t.Name)

	addedTorrent, err := client.AddTorrent(ctx, magnet)
	if err != nil {
		s.logger.Warn().Err(err).Msgf("autoselect: Error adding torrent %q", t.Name)
		return nil, err
	}

	// Override magnet link
	t.MagnetLink = magnet

	// Only one file, use it
	if len(addedTorrent.Files()) == 1 {
		tFile := addedTorrent.Files()[0]
		// Garceslab Anime: unless it is a file of another season of an absolutely-numbered
		// entry ("S05E07" for episode 7, season_guard.go).
		if s.singleTorrentFileRejected(media, tFile.DisplayPath(), episodeNumber) {
			go func() {
				_ = client.RemoveTorrent(addedTorrent.InfoHash().AsString())
			}()
			return nil, fmt.Errorf("episode not found")
		}
		addedTorrent.DownloadAll()
		return &Result{
			Torrent:         addedTorrent,
			File:            tFile,
			OriginalTorrent: t,
		}, nil
	}

	// get file paths
	filepaths := lo.Map(addedTorrent.Files(), func(f *torrent.File, _ int) string {
		return f.DisplayPath()
	})

	if len(filepaths) == 0 {
		return nil, fmt.Errorf("no files found")
	}

	// Remove the torrent
	cancel := func() {
		go func() {
			_ = client.RemoveTorrent(addedTorrent.InfoHash().AsString())
		}()
	}

	analyzer := torrentanalyzer.NewAnalyzer(&torrentanalyzer.NewAnalyzerOptions{
		Logger:              s.logger,
		Filepaths:           filepaths,
		Media:               media,
		PlatformRef:         s.platform,
		MetadataProviderRef: s.metadataProvider,
		ForceMatch:          true,
		HookManager:         s.hooks,
	})

	analysis, err := analyzer.AnalyzeTorrentFiles()
	if err != nil {
		cancel()
		return nil, err
	}

	// Garceslab Anime: the analyzer's match, minus files of another season (season_guard.go).
	analysisFile, err := s.chooseTorrentClientFile(media, analysis, episodeNumber)
	if err != nil {
		cancel()
		return nil, err
	}

	// Download the file and unselect the rest
	for i, f := range addedTorrent.Files() {
		if i != analysisFile.GetIndex() {
			f.SetPriority(torrent.PiecePriorityNone)
		}
	}
	tFile := addedTorrent.Files()[analysisFile.GetIndex()]
	tFile.Download()

	s.log(fmt.Sprintf("Selected file: %s", tFile.DisplayPath()))

	return &Result{
		Torrent:         addedTorrent,
		File:            tFile,
		AnalysisFile:    analysisFile,
		OriginalTorrent: t,
	}, nil
}

func (s *AutoSelect) selectFileFromDebrid(
	ctx context.Context,
	media *anilist.CompleteAnime,
	episodeNumber int,
	t *hibiketorrent.AnimeTorrent,
	providerExt extension.AnimeTorrentProviderExtension,
	client debrid.Provider,
) (*Result, error) {

	s.logger.Trace().Msgf("autoselect: Getting torrent magnet")
	magnet, err := providerExt.GetProvider().GetTorrentMagnetLink(t)
	if err != nil {
		s.logger.Warn().Err(logging.RedactError(err)).Msgf("autoselect: Error scraping magnet link for %s", t.Name) // #278
		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Override magnet link
	t.MagnetLink = magnet

	s.logger.Debug().Msgf("autoselect: Checking debrid info for %s", t.Name) // Garceslab Anime: name, not the provider link

	timer := stepTimerFrom(ctx) // Garceslab Anime: step timings (timings.go)
	lookupStart := time.Now()
	info, err := client.GetTorrentInfo(debrid.GetTorrentInfoOptions{
		MagnetLink: magnet,
		InfoHash:   t.InfoHash,
	})
	timer.addFileList(time.Since(lookupStart))
	analyzeStart := time.Now()
	defer func() { timer.addAnalyze(time.Since(analyzeStart)) }()
	if err != nil {
		s.logger.Warn().Err(err).Msgf("autoselect: Error getting debrid info %s", t.Name)
		return nil, err
	}

	filepaths := lo.Map(info.Files, func(f *debrid.TorrentItemFile, _ int) string {
		return f.Path
	})

	if len(filepaths) == 0 {
		return nil, fmt.Errorf("no files found")
	}

	analyzer := torrentanalyzer.NewAnalyzer(&torrentanalyzer.NewAnalyzerOptions{
		Logger:              s.logger,
		Filepaths:           filepaths,
		Media:               media,
		PlatformRef:         s.platform,
		MetadataProviderRef: s.metadataProvider,
		ForceMatch:          true,
		HookManager:         s.hooks,
	})

	analysis, err := analyzer.AnalyzeTorrentFiles()
	if err != nil {
		return nil, err
	}

	// Garceslab Anime: falls back to the single video file / season-episode mapping / absolute
	// marker when the AniDB episode doesn't match (debrid_file_fallback.go).
	analysisFile, _, err := s.chooseDebridFile(media, analysis, episodeNumber, t)
	if err != nil {
		return nil, err
	}

	tFile := info.Files[analysisFile.GetIndex()]
	s.logger.Debug().Msgf("autoselect: Selected debrid file %s", tFile.Name)
	s.log(fmt.Sprintf("Selected debrid file: %s", tFile.Name))

	return &Result{
		DebridTorrent:   info,
		DebridFileID:    tFile.ID,
		AnalysisFile:    analysisFile,
		OriginalTorrent: t,
	}, nil
}
