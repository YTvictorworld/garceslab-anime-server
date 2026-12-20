package torrentstream

import (
	"context"
	"fmt"
	"path/filepath"
	"seanime/internal/modules/catalog/contracts/anilist"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	playbackcontracts "seanime/internal/modules/playback/contracts"
	"seanime/internal/shared/logging"
	"seanime/internal/util"
	"seanime/internal/util/comparison"
	"slices"
	"sync"

	"github.com/5rahim/habari"
	"github.com/anacrolix/torrent"
)

type (
	FilePreview struct {
		Path                  string `json:"path"`
		DisplayPath           string `json:"displayPath"`
		DisplayTitle          string `json:"displayTitle"`
		EpisodeNumber         int    `json:"episodeNumber"`
		RelativeEpisodeNumber int    `json:"relativeEpisodeNumber"`
		IsLikely              bool   `json:"isLikely"`
		Index                 int    `json:"index"`
	}

	GetTorrentFilePreviewsOptions struct {
		Torrent        *hibiketorrent.AnimeTorrent
		Magnet         string
		EpisodeNumber  int
		AbsoluteOffset int
		Media          *anilist.BaseAnime
	}
)

func (r *Repository) GetTorrentFilePreviewsFromManualSelection(opts *GetTorrentFilePreviewsOptions) (ret []*FilePreview, err error) {
	defer util.HandlePanicInModuleWithError("torrentstream/GetTorrentFilePreviewsFromManualSelection", &err)

	if opts.Torrent == nil || opts.Magnet == "" || opts.Media == nil {
		return nil, &playbackcontracts.FilePreviewsError{
			Reason:  playbackcontracts.FileListInvalidTorrent,
			Message: "No release to read the files of: the torrent, its magnet link or the anime is missing.",
			Err:     errInvalidPreviewOptions,
		}
	}

	r.logger.Trace().Str("hash", opts.Torrent.InfoHash).Msg("torrentstream: Getting file previews for torrent selection")

	// #151: the file chooser gives up before the TV's request does (45 s), so the TV gets the
	// reason instead of its own timeout.
	ctx, cancel := context.WithTimeout(context.Background(), previewMetadataTimeout)
	defer cancel()
	selectedTorrent, err := r.client.AddTorrentForPreview(ctx, opts.Magnet)
	if err != nil {
		r.logger.Error().Err(logging.RedactError(err)).Str("magnet", logging.RedactMagnet(opts.Magnet)).Msg("torrentstream: Error adding torrent") // #278: no tracker passkey
		return nil, filePreviewsError(err)                                                                                                         // #151: with its reason
	}

	// #151: an empty list is answered as [], not left out.
	ret = make([]*FilePreview, 0, len(selectedTorrent.Files()))

	fileMetadataMap := make(map[string]*habari.Metadata)
	wg := sync.WaitGroup{}
	mu := sync.RWMutex{}
	wg.Add(len(selectedTorrent.Files()))
	for _, file := range selectedTorrent.Files() {
		go func(file *torrent.File) {
			defer wg.Done()
			defer util.HandlePanicInModuleThen("debridstream/GetTorrentFilePreviewsFromManualSelection", func() {})

			metadata := habari.Parse(filepath.Base(file.Path()))
			mu.Lock()
			fileMetadataMap[file.Path()] = metadata
			mu.Unlock()
		}(file)
	}
	wg.Wait()

	containsAbsoluteEps := false
	for _, metadata := range fileMetadataMap {
		if len(metadata.EpisodeNumber) == 1 {
			ep := util.StringToIntMust(metadata.EpisodeNumber[0])
			if ep > opts.Media.GetTotalEpisodeCount() {
				containsAbsoluteEps = true
				break
			}
		}
	}

	wg = sync.WaitGroup{}
	mu2 := sync.Mutex{}

	for i, file := range selectedTorrent.Files() {
		wg.Add(1)
		go func(i int, file *torrent.File) {
			defer wg.Done()
			defer util.HandlePanicInModuleThen("torrentstream/GetTorrentFilePreviewsFromManualSelection", func() {})

			mu.RLock()
			metadata := fileMetadataMap[file.Path()]
			mu.RUnlock()

			displayTitle := filepath.Base(file.Path())

			isLikely := false
			parsedEpisodeNumber := -1

			if metadata != nil && !comparison.ValueContainsSpecial(displayTitle) && !comparison.ValueContainsNC(displayTitle) {
				if len(metadata.EpisodeNumber) == 1 {
					ep := util.StringToIntMust(metadata.EpisodeNumber[0])
					parsedEpisodeNumber = ep
					displayTitle = fmt.Sprintf("Episode %d", ep)
					if metadata.EpisodeTitle != "" {
						displayTitle = fmt.Sprintf("%s - %s", displayTitle, metadata.EpisodeTitle)
					}
				}
			}

			if !containsAbsoluteEps {
				isLikely = parsedEpisodeNumber == opts.EpisodeNumber
			}

			mu2.Lock()
			// Get the file preview
			ret = append(ret, &FilePreview{
				Path:          file.Path(),
				DisplayPath:   filepath.Base(file.Path()),
				DisplayTitle:  displayTitle,
				EpisodeNumber: parsedEpisodeNumber,
				IsLikely:      isLikely,
				Index:         i,
			})
			mu2.Unlock()
		}(i, file)
	}

	wg.Wait()

	// sort by index
	slices.SortFunc(ret, func(a, b *FilePreview) int {
		return a.Index - b.Index
	})

	// Garceslab Anime (#151): the torrent is not dropped here. A stream start on the same release
	// gets the same torrent from the client and may be using it already (the user pressed play
	// while the list loaded); the next torrent added drops it (dropExcessTorrents), or the idle
	// cleanup after a few minutes unused (AddTorrentForPreview), and a start on this release
	// meanwhile finds its metadata at once.
	r.logger.Debug().Str("hash", opts.Torrent.InfoHash).Msg("torrentstream: Got file previews for torrent selection")

	return
}
