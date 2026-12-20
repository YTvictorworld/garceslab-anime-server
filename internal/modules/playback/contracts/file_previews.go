package playback

// Garceslab Anime (#151): why the file list of a release the user picked by hand can't be shown.
// Clients used to get only a text and showed "No files found inside this release" for every
// failure, also for a release the debrid service has no cache for yet, which can still be played.
// The reason is a stable code (the web API answers it as "errorCode"); no reason names the debrid
// service.
//
// An empty list is not an error: the release was read and holds no video file.

// FilePreviewsReason is the machine code of a FilePreviewsError.
type FilePreviewsReason string

const (
	// FileListPending: the release's file list couldn't be read in time (a debrid service with
	// no cache for it, or a torrent whose peers didn't send its metadata soon enough). The
	// release isn't broken: see FilePreviewsError.CanStartWithoutFile.
	FileListPending FilePreviewsReason = "FILE_LIST_PENDING"
	// FileListDebridError: the debrid service failed (down, rate limit, not signed in…).
	FileListDebridError FilePreviewsReason = "DEBRID_ERROR"
	// FileListTorrentError: the torrent client failed.
	FileListTorrentError FilePreviewsReason = "TORRENT_ERROR"
	// FileListInvalidTorrent: the release can't be used (no torrent, no magnet link).
	FileListInvalidTorrent FilePreviewsReason = "INVALID_TORRENT"
)

// FilePreviewsError is a failed file list of a release, with its reason. Error() is the text a
// client may show: it names no debrid service and holds no link.
type FilePreviewsError struct {
	Reason FilePreviewsReason
	// Message is the text a client may show.
	Message string
	// Retryable: asking again later can work.
	Retryable bool
	// CanStartWithoutFile: the stream can be started with this release and no file chosen
	// (auto-select, or a start without a file): the server adds the release and picks the
	// episode's file once the service knows the files.
	CanStartWithoutFile bool
	// Err is the cause, for errors.Is and the logs.
	Err error
}

func (e *FilePreviewsError) Error() string { return e.Message }
func (e *FilePreviewsError) Unwrap() error { return e.Err }

// The web API answers a FilePreviewsError with its reason (internal/shared/httpx's Coded): status
// 500, as before the reasons existed, "errorCode", "retryable" and, for FileListPending,
// "details": {"canStartWithoutFile": …}.

func (e *FilePreviewsError) ErrorCode() string { return string(e.Reason) }
func (e *FilePreviewsError) IsRetryable() bool { return e.Retryable }

// ErrorDetails is FilePreviewsDetails for FileListPending, else nil.
func (e *FilePreviewsError) ErrorDetails() any {
	if e.Reason != FileListPending {
		return nil
	}
	return FilePreviewsDetails{CanStartWithoutFile: e.CanStartWithoutFile}
}

// FilePreviewsDetails is the "details" of a FILE_LIST_PENDING answer.
type FilePreviewsDetails struct {
	// CanStartWithoutFile: auto-select or a start without a file can still play the release.
	CanStartWithoutFile bool `json:"canStartWithoutFile"`
}

// InvalidTorrentError is a release whose magnet link couldn't be read (the search extension
// failed or is gone). message is what a client may read: redact it first.
func InvalidTorrentError(message string, err error) *FilePreviewsError {
	return &FilePreviewsError{Reason: FileListInvalidTorrent, Message: message, Err: err}
}
