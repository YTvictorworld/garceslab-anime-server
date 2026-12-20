package debridstream

// Garceslab Anime (#151): the reason a release's file list can't be shown, so the file chooser
// can say it (and offer auto-select) instead of "No files found inside this release".

import (
	"errors"
	debrid "seanime/internal/modules/debrid/contracts"
	playback "seanime/internal/modules/playback/contracts"
)

// errInvalidPreviewOptions: the file list was asked without a torrent, a magnet link or a media.
var errInvalidPreviewOptions = errors.New("debridstream: invalid file preview options")

// fileListPendingMessage is what the file chooser shows for a release the service has no cache
// for and whose file list it couldn't read in time. It never names the service.
const fileListPendingMessage = "This release isn't cached at the debrid service yet, so its file list couldn't be read in time. " +
	"Use auto-select or start it without picking a file: the episode's file is chosen once its files are known."

// fileListPendingRetryMessage is the same for a service that can't list an added release's
// files: only asking again later can help.
const fileListPendingRetryMessage = "This release isn't cached at the debrid service yet, so its file list couldn't be read in time. " +
	"Try again in a moment or pick another release."

// filePreviewsError is the error of a failed file list read, with its reason. canStartWithoutFile
// tells whether the service can add the release and list its files afterwards (pending_files.go).
func filePreviewsError(err error, canStartWithoutFile bool) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, debrid.ErrFileListUnavailable) {
		msg := fileListPendingRetryMessage
		if canStartWithoutFile {
			msg = fileListPendingMessage
		}
		return &playback.FilePreviewsError{
			Reason:              playback.FileListPending,
			Message:             msg,
			Retryable:           true,
			CanStartWithoutFile: canStartWithoutFile,
			Err:                 err,
		}
	}
	// Not signed in or no service set up: asking again won't help until the settings change.
	retryable := !errors.Is(err, ErrProviderNotSet) &&
		!errors.Is(err, debrid.ErrNotAuthenticated) &&
		!errors.Is(err, debrid.ErrFailedToAuthenticate)
	return &playback.FilePreviewsError{
		Reason:    playback.FileListDebridError,
		Message:   clientError(err).Error(), // no link, no service name
		Retryable: retryable,
		Err:       err,
	}
}
