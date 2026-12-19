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
	"errors"
	"fmt"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/playback/domain"
	"strings"
	"time"
)

// supportsPendingFiles tells whether the service can list an added torrent's files.
func supportsPendingFiles(p debrid.Provider) bool {
	_, ok := p.(debrid.AddedTorrentFileLister)
	return ok
}

// pendingFilesMessage is the status text while the service fetches the release's metadata. It
// never names the service: clients mustn't learn which one the server uses.
func pendingFilesMessage() string {
	return "Waiting for the release's files…"
}

// errDownloadStalled is the cause of a wait for the file list that gave up because the
// download stopped making progress (domain.StartPolicy.FilesWaitGivesUp).
var errDownloadStalled = errors.New("the download stopped making progress")

// stalledError is a wait that gave up on a stalled download, with the reason in plain words
// ("the download stopped: no progress for 45s (at 12%)").
type stalledError struct{ reason string }

func (e *stalledError) Error() string { return e.reason }
func (e *stalledError) Unwrap() error { return errDownloadStalled }

// downloadingMessage is the status text while the service downloads a release added without
// its file list: "Downloading… 37%". It never names the service.
func downloadingMessage(percent int) string {
	return fmt.Sprintf("Downloading… %d%%", percent)
}

// stalledMessage is the client's text when the start gave up on a stalled download: plain
// words and what to do ("The download stopped: no progress for 45s (at 12%). Try another
// release.").
func stalledMessage(err error) string {
	reason := err.Error()
	if reason != "" {
		reason = strings.ToUpper(reason[:1]) + reason[1:]
	}
	return reason + ". Try another release."
}

// waitForAddedFiles reads the file list of the account's torrent id every policy.FilesPoll until
// it has files or ctx ends. It gives up when the download the service reports stops moving for
// policy.FilesStall, or when only weak signs (peers coming and going) come without a byte for
// policy.FilesNoDataLimit (a *stalledError), or after the policy.FilesLimit ceiling (plan §4.6 bis: no
// fixed short limit, a slow download that keeps moving isn't cut). Transient read errors are
// retried (policy.FilesReadFailures in a row end the wait).
//
// onProgress (may be nil) hears every read on which the service reported the download.
func waitForAddedFiles(ctx context.Context, policy domain.StartPolicy, metadata TorrentMetadata, id string, onProgress func(domain.DownloadSnapshot)) (*debrid.TorrentInfo, error) {
	if metadata == nil {
		return nil, errNoAddedFileLister
	}
	began := time.Now()
	lastMove, lastAdvance := began, began
	var last domain.DownloadSnapshot
	tick := time.NewTicker(policy.FilesPoll)
	defer tick.Stop()
	var lastErr error
	failures := 0
	for {
		files, err := metadata.AddedFiles(id)
		switch {
		case err == nil && files.Ready:
			return files.Info, nil
		case err != nil:
			lastErr = err
			failures++
			if failures >= policy.FilesReadFailures {
				return nil, fmt.Errorf("could not read the release's files: %w", err)
			}
		default:
			failures = 0
			if files.Progress.Moved(last) {
				lastMove = time.Now()
			}
			if files.Progress.Advanced(last) {
				lastAdvance = time.Now()
			}
			if files.Progress.Reported {
				last = files.Progress
				if onProgress != nil {
					onProgress(files.Progress)
				}
			}
		}
		if reason, stalled, gaveUp := policy.FilesWaitGivesUp(time.Since(began), time.Since(lastMove), time.Since(lastAdvance), last); gaveUp {
			if stalled {
				return nil, &stalledError{reason: reason}
			}
			if lastErr != nil {
				return nil, fmt.Errorf("%s: %w", reason, lastErr)
			}
			return nil, fmt.Errorf("%s (no one sharing it?)", reason)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-tick.C:
		}
	}
}

// resolvePendingFile waits for the file list of the added torrent id (TorrentMetadata) and
// chooses the episode's file in it (FilePicker), as for a release whose list was known before
// adding it.
func (r *Repository) resolvePendingFile(ctx context.Context, policy domain.StartPolicy, ports startPorts, id string, t *hibiketorrent.AnimeTorrent, media *anilist.CompleteAnime, episodeNumber int, fileIndex *int, onProgress func(domain.DownloadSnapshot)) (fileId, filepath string, err error) {
	start := time.Now()
	info, err := waitForAddedFiles(ctx, policy, ports.metadata, id, onProgress)
	if err != nil {
		return "", "", err
	}
	r.logger.Info().Msgf("debridstream: File list of %q read from the account after %s (%d files)", t.Name, time.Since(start).Round(time.Millisecond), len(info.Files))
	return ports.files.PickFile(info, t, media, episodeNumber, fileIndex)
}
