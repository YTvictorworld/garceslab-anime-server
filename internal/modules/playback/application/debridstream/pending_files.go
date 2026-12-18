package debridstream

// Garceslab Anime: playing a release the debrid service has no cache for and whose file list it
// couldn't read before adding it (debrid/pending_files.go).
//
// Without this, picking such a release (by hand, or "Wait for the release with my language")
// failed after 10 s with "torbox: torrent info timed out" and nothing was added to TorBox:
// TorBox reads an uncached torrent's file list from the BitTorrent network, and for a fresh
// release with few peers that takes longer, or doesn't finish until the torrent is downloaded.
// The release is now added first, and its file is chosen from the account's file list as soon
// as TorBox has the metadata.

import (
	"context"
	"fmt"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/playback/domain"
	"time"
)

// supportsPendingFiles tells whether the service can list an added torrent's files.
func supportsPendingFiles(p debrid.Provider) bool {
	_, ok := p.(debrid.AddedTorrentFileLister)
	return ok
}

// pendingFilesMessage is the status text while the service fetches the release's metadata.
func pendingFilesMessage(provider string) string {
	return fmt.Sprintf("Waiting for %s to find the release's files…", provider)
}

// waitForAddedFiles reads the file list of the account's torrent id every policy.FilesPoll until
// it has files, ctx ends or policy.FilesLimit passes. Transient read errors are retried
// (policy.FilesReadFailures in a row end the wait).
func waitForAddedFiles(ctx context.Context, policy domain.StartPolicy, provider debrid.Provider, id string) (*debrid.TorrentInfo, error) {
	lister, ok := provider.(debrid.AddedTorrentFileLister)
	if !ok {
		return nil, fmt.Errorf("the debrid service can't list the files of an added torrent")
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, policy.FilesLimit)
	defer cancel()
	tick := time.NewTicker(policy.FilesPoll)
	defer tick.Stop()
	var lastErr error
	failures := 0
	for {
		info, err := lister.AddedTorrentFiles(id)
		switch {
		case err == nil && info != nil && len(info.Files) > 0:
			return info, nil
		case err != nil:
			lastErr = err
			failures++
			if failures >= policy.FilesReadFailures {
				return nil, fmt.Errorf("could not read the release's files: %w", err)
			}
		default:
			failures = 0
		}
		select {
		case <-ctx.Done():
			if parent.Err() == nil { // our limit, not the stream's end
				if lastErr != nil {
					return nil, fmt.Errorf("the release's files were not found within %s: %w", policy.FilesLimit, lastErr)
				}
				return nil, fmt.Errorf("the release's files were not found within %s (no one sharing it?)", policy.FilesLimit)
			}
			return nil, parent.Err()
		case <-tick.C:
		}
	}
}

// resolvePendingFile waits for the file list of the added torrent id and chooses the episode's
// file in it, as for a release whose list was known before adding it.
func (r *Repository) resolvePendingFile(ctx context.Context, policy domain.StartPolicy, provider debrid.Provider, id string, t *hibiketorrent.AnimeTorrent, media *anilist.CompleteAnime, episodeNumber int, fileIndex *int) (fileId, filepath string, err error) {
	start := time.Now()
	info, err := waitForAddedFiles(ctx, policy, provider, id)
	if err != nil {
		return "", "", err
	}
	r.logger.Info().Msgf("debridstream: File list of %q read from the account after %s (%d files)", t.Name, time.Since(start).Round(time.Millisecond), len(info.Files))
	pt, err := r.chooseManualFile(info, t, media, episodeNumber, fileIndex)
	if err != nil {
		return "", "", err
	}
	return pt.fileId, pt.filepath, nil
}
