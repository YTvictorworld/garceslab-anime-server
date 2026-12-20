package torrentstream

// Garceslab Anime (#151): the reason a release's file list can't be shown, so the file chooser
// can say it instead of "No files found inside this release".

import (
	"context"
	"errors"
	playbackcontracts "seanime/internal/modules/playback/contracts"
	"seanime/internal/shared/logging"
	"time"
)

// previewMetadataTimeout bounds the wait for a torrent's metadata when the file chooser asks for
// its files: below the TV app's request timeout (45 s), so the TV gets FILE_LIST_PENDING and its
// text instead of a timeout of its own. A stream start still waits up to a minute.
const previewMetadataTimeout = 30 * time.Second

// errInvalidPreviewOptions: the file list was asked without a torrent, a magnet link or a media.
var errInvalidPreviewOptions = errors.New("torrentstream: invalid file preview options")

// fileListTimeoutMessage is what the file chooser shows when the torrent's peers didn't send
// its file list in time. A stream start would wait for the same list, so only asking again or
// another release helps.
const fileListTimeoutMessage = "This release's file list couldn't be read from its peers in time. " +
	"Try again in a moment or pick another release."

// filePreviewsError is the error of a failed file list read, with its reason.
func filePreviewsError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, errTorrentInfoTimeout) || errors.Is(err, context.DeadlineExceeded) {
		return &playbackcontracts.FilePreviewsError{
			Reason:    playbackcontracts.FileListPending,
			Message:   fileListTimeoutMessage,
			Retryable: true,
			Err:       err,
		}
	}
	return &playbackcontracts.FilePreviewsError{
		Reason:    playbackcontracts.FileListTorrentError,
		Message:   logging.RedactError(err).Error(), // #278: no tracker passkey
		Retryable: true,
		Err:       err,
	}
}
