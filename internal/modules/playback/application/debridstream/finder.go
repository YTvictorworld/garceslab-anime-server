package debridstream

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"seanime/internal/database/db_bridge"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/anime"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	releases "seanime/internal/modules/releases/contracts"
	"seanime/internal/shared/logging"
	"seanime/internal/util"
	"strconv"

	"github.com/samber/lo"
)

type (
	playbackTorrent struct {
		torrent  *hibiketorrent.AnimeTorrent
		fileId   string
		filepath string
		timings  releases.StepTimings // Garceslab Anime: auto-select step durations (#43)
		// Garceslab Anime (#54): set when torrent isn't cached and was picked for
		// the profile's subtitle language; started instead when the debrid service
		// can't prepare torrent in time.
		fallback     *playbackTorrent
		waitLanguage string
		// Garceslab Anime: set when the service couldn't list torrent's files before it is
		// added; the file is chosen after adding it (pending_files.go). fileIndex is the
		// file the user picked, if any.
		pendingFiles bool
		fileIndex    *int
	}
)

// onProgress receives the subtitle-aware step's progress text (Garceslab Anime; may be nil).
func (r *Repository) findBestTorrent(ctx context.Context, provider debrid.Provider, media *anilist.CompleteAnime, episodeNumber int, onProgress func(string)) (ret *playbackTorrent, err error) {

	defer util.HandlePanicInModuleWithError("debridstream/findBestTorrent", &err)

	r.logger.Debug().Msgf("debridstream: Finding best torrent for %s, Episode %d", media.GetTitleSafe(), episodeNumber)

	profile, found := db_bridge.FindAutoSelectProfileCtx(ctx, r.db) // profiles-hook: the requesting profile
	if !found {
		resolution := r.preferredResolution(ctx) // #101: the requesting profile's
		if resolution == "" {
			resolution = "1080p"
		}
		profile = &anime.AutoSelectProfile{
			Resolutions: []string{resolution},
			MinSeeders:  0,
		}
	}

	// Prioritize cached torrents
	postSearchSort := func(torrents []*hibiketorrent.AnimeTorrent) []*releases.TorrentWithCacheStatus {
		if len(torrents) == 0 {
			return []*releases.TorrentWithCacheStatus{}
		}

		// Check cached status
		hashes := make([]string, 0)
		for _, t := range torrents {
			if t.InfoHash != "" {
				hashes = append(hashes, t.InfoHash)
			}
		}

		instantAvail := provider.GetInstantAvailability(hashes)

		result := make([]*releases.TorrentWithCacheStatus, 0, len(torrents))
		for _, t := range torrents {
			_, isCached := instantAvail[t.InfoHash]
			result = append(result, &releases.TorrentWithCacheStatus{
				Torrent:  t,
				IsCached: isCached,
			})
		}

		return result
	}

	if r.autoSelect == nil {
		return nil, errReleasesUnavailable
	}
	result, err := r.autoSelect.FindBestTorrent(
		ctx,
		media,
		episodeNumber,
		profile,
		releases.SelectionModeDebrid,
		postSearchSort,
		nil,
		provider,
		releases.WithTrackProbe(r.trackProbeOptions(ctx, provider, profile, onProgress)), // Garceslab Anime
	)
	if err != nil {
		r.logger.Error().Err(err).Msg("debridstream: Auto-select failed")
		if err.Error() == "no torrents found" {
			return nil, fmt.Errorf("no torrents found, please select manually")
		}
		return nil, err
	}

	if result.DebridTorrent == nil {
		return nil, fmt.Errorf("failed to find torrent")
	}

	// Log success
	r.logger.Info().Msgf("debridstream: Auto-selected torrent: %s", result.OriginalTorrent.Name)
	r.logger.Debug().Msgf("debridstream: Selected file ID: %s", result.DebridFileID)

	if result.FileListPending && !supportsPendingFiles(provider) { // Garceslab Anime (pending_files.go)
		return nil, fmt.Errorf("could not read the file list of %q", result.OriginalTorrent.Name)
	}

	ret = &playbackTorrent{
		torrent:      result.OriginalTorrent,
		fileId:       result.DebridFileID,
		filepath:     analysisPath(result),
		timings:      result.Timings,
		pendingFiles: result.FileListPending,
	}
	if fb := result.Fallback; fb != nil && fb.OriginalTorrent != nil && fb.DebridTorrent != nil {
		ret.fallback = &playbackTorrent{torrent: fb.OriginalTorrent, fileId: fb.DebridFileID, filepath: analysisPath(fb)}
		ret.waitLanguage = result.WaitLanguage
	}

	return ret, nil
}

// analysisPath is the analyzed file's path of an auto-select result, or "".
func analysisPath(res *releases.Result) string {
	if res == nil || res.AnalysisFile == nil {
		return ""
	}
	return res.AnalysisFile.GetPath()
}

// findBestTorrentFromManualSelection is like findBestTorrent but for a pre-selected torrent
func (r *Repository) findBestTorrentFromManualSelection(provider debrid.Provider, t *hibiketorrent.AnimeTorrent, media *anilist.CompleteAnime, episodeNumber int, chosenFileIndex *int) (ret *playbackTorrent, err error) {

	// Garceslab Anime: name the release, not the provider's link (it can hold private config, #79).
	r.logger.Debug().Msgf("debridstream: Analyzing torrent %q for %s", t.Name, media.GetTitleSafe())

	// Check if the torrent is cached
	notCached := false
	if t.InfoHash != "" {
		instantAvail := provider.GetInstantAvailability([]string{t.InfoHash})
		if len(instantAvail) == 0 {
			r.logger.Warn().Msg("debridstream: Torrent is not cached")
			// We'll still continue since the user specifically selected this torrent
			notCached = true
		}
	}

	// Get the magnet link
	magnet, err := r.torrentRepository.ResolveMagnetLink(t)
	if err != nil {
		// #278: a search plugin's error can quote its tracker's download URL, with the passkey.
		r.logger.Error().Err(logging.RedactServiceError(err)).Msgf("debridstream: Error scraping magnet link for %q", t.Name)
		return nil, fmt.Errorf("could not get magnet link of %q", t.Name)
	}

	// Set the magnet link
	t.MagnetLink = magnet

	// Garceslab Anime (plan §4.6 bis): the service just said it has no cache for the release, so
	// its file list could only come from the BitTorrent network, a lookup that takes about 10 s
	// and almost never finishes for a fresh release. Skip it: add the release straight away and
	// choose its file from the account's list (pending_files.go), with the same choice as below
	// (the only file, or the analyzer). A service that can't list an added torrent's files still
	// needs the lookup. If the release was cached after all (a failed availability check), the
	// account lists its files at the first read.
	//
	// Not when the user picked a file: its index is a position in the file list they were shown
	// (the previews, from this lookup, which the service remembers, so it costs nothing now),
	// and the account's list can come in another order and leaves out nameless entries (files
	// are matched by path, never by position).
	if notCached && chosenFileIndex == nil && supportsPendingFiles(provider) {
		r.logger.Info().Msgf("debridstream: %q is not cached, adding it without looking up its file list first", t.Name)
		return &playbackTorrent{torrent: t, pendingFiles: true, fileIndex: chosenFileIndex}, nil
	}

	// Get the torrent info from the debrid provider
	info, err := provider.GetTorrentInfo(debrid.GetTorrentInfoOptions{
		MagnetLink: t.MagnetLink,
		InfoHash:   t.InfoHash,
	})
	if err != nil {
		// Garceslab Anime: a release the service has no cache for and whose file list it
		// couldn't read yet is added first; its file is chosen from the account once the
		// service has its metadata (pending_files.go).
		if errors.Is(err, debrid.ErrFileListUnavailable) && supportsPendingFiles(provider) {
			r.logger.Info().Str("error", logging.RedactServiceText(err.Error())).Msgf("debridstream: File list of %q not available yet, it will be read after adding the torrent", t.Name)
			return &playbackTorrent{torrent: t, pendingFiles: true, fileIndex: chosenFileIndex}, nil
		}
		// Garceslab Anime: name the release, not the provider's link (it can hold private config).
		r.logger.Error().Err(logging.RedactServiceError(err)).Msgf("debridstream: Error getting the file list of %q", t.Name)
		return nil, err
	}

	return r.chooseManualFile(info, t, media, episodeNumber, chosenFileIndex)
}

// chooseManualFile picks the episode's file of a manually selected torrent from its file list
// (Garceslab Anime: moved out of findBestTorrentFromManualSelection so a file list read after
// adding the torrent, pending_files.go, goes through the same choice).
func (r *Repository) chooseManualFile(info *debrid.TorrentInfo, t *hibiketorrent.AnimeTorrent, media *anilist.CompleteAnime, episodeNumber int, chosenFileIndex *int) (*playbackTorrent, error) {
	// If the torrent has only one file, return it
	if len(info.Files) == 1 {
		return &playbackTorrent{torrent: t, fileId: info.Files[0].ID, filepath: info.Files[0].Path}, nil
	}

	var fileIndex int

	// If the file index is already selected
	if chosenFileIndex != nil {
		fileIndex = *chosenFileIndex
	} else {
		// We know the torrent has multiple files, so we'll need to analyze it
		filepaths := lo.Map(info.Files, func(f *debrid.TorrentItemFile, _ int) string {
			return f.Path
		})

		if len(filepaths) == 0 {
			r.logger.Error().Msg("debridstream: No files found in the torrent")
			return nil, fmt.Errorf("no files found in the torrent")
		}

		if r.releases == nil {
			return nil, errReleasesUnavailable
		}
		// Analyze torrent files (the releases module's torrent analysis)
		analysis, err := r.releases.TorrentAnalyzer().AnalyzeTorrentFiles(releases.AnalyzeOptions{
			Logger:     r.logger,
			Filepaths:  filepaths,
			Media:      media,
			ForceMatch: true,
		})
		if err != nil {
			r.logger.Warn().Err(err).Msg("debridstream: Error analyzing torrent files")
			return nil, err
		}

		analysisFile, found := analysis.GetFileByAniDBEpisode(strconv.Itoa(episodeNumber))
		// Check if analyzer found the episode
		if !found {
			r.logger.Error().Msgf("debridstream: Failed to auto-select episode from torrent %s", t.Name)
			return nil, episodeNotFoundError(episodeNumber, filepaths)
		}

		r.logger.Debug().Msgf("debridstream: Found corresponding file for episode %s: %s", strconv.Itoa(episodeNumber), analysisFile.GetName())

		fileIndex = analysisFile.GetIndex()
	}

	if fileIndex < 0 || fileIndex >= len(info.Files) { // Garceslab Anime: no panic on a stale index
		return nil, fmt.Errorf("file %d not found in the torrent (%d files)", fileIndex, len(info.Files))
	}
	tFile := info.Files[fileIndex]
	r.logger.Debug().Str("file", util.SpewT(tFile)).Msgf("debridstream: Selected file %s", tFile.Name)
	r.logger.Debug().Msgf("debridstream: Selected torrent %s", t.Name)

	return &playbackTorrent{torrent: t, fileId: tFile.ID, filepath: tFile.Path}, nil
}

// seasonEpisodeName finds "S04E07" in a file name: a season of 2 or more and an episode.
func seasonEpisodeName() *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:^|[^a-z0-9])S(\d{1,2})E(\d{1,4})(?:[^0-9]|$)`)
}

// episodeNotFoundError is the error of a release without the episode's file. When its video
// files are named by season and episode (S04E07) and the episode metadata couldn't place them in
// the anime's absolute numbering (#150), it says so instead of a bare "could not find".
func episodeNotFoundError(episodeNumber int, filepaths []string) error {
	re := seasonEpisodeName()
	for _, p := range filepaths {
		if !util.IsValidVideoExtension(path.Ext(p)) {
			continue
		}
		m := re.FindStringSubmatch(path.Base(p))
		if m == nil {
			continue
		}
		if season, _ := strconv.Atoi(m[1]); season >= 2 {
			return fmt.Errorf("could not find episode %d in torrent: its files are numbered by season and episode (S%sE%s), and the episode list doesn't say which of them is episode %d; choose another release", episodeNumber, m[1], m[2], episodeNumber)
		}
	}
	return fmt.Errorf("could not find episode %d in torrent", episodeNumber)
}
