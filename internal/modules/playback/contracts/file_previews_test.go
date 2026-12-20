package playback

// #151: the file chooser routes answer a FilePreviewsError with its reason as a machine code,
// keeping the status (500) and the "error" text clients read today.

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"seanime/internal/shared/httpx"
	"seanime/internal/shared/logging"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func answer(t *testing.T, err error) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	require.NoError(t, httpx.Error(echo.New().NewContext(httptest.NewRequest(http.MethodPost, "/", nil), rec), err))
	return rec.Code, rec.Body.String()
}

func TestFilePreviewsAnswer_Pending(t *testing.T) {
	code, body := answer(t, &FilePreviewsError{
		Reason: FileListPending, Message: "Not cached yet.", Retryable: true, CanStartWithoutFile: true,
		Err: errors.New("torbox: no file list"),
	})
	assert.Equal(t, http.StatusInternalServerError, code, "the status clients rely on")
	assert.JSONEq(t, `{"error":"Not cached yet.","errorCode":"FILE_LIST_PENDING","retryable":true,"details":{"canStartWithoutFile":true}}`, body)
	assert.NotContains(t, body, "torbox", "the cause is never written")

	_, body = answer(t, &FilePreviewsError{Reason: FileListPending, Message: "Try again.", Retryable: true})
	assert.JSONEq(t, `{"error":"Try again.","errorCode":"FILE_LIST_PENDING","retryable":true,"details":{"canStartWithoutFile":false}}`, body)
}

func TestFilePreviewsAnswer_DebridError(t *testing.T) {
	code, body := answer(t, &FilePreviewsError{Reason: FileListDebridError, Message: "debrid service: not authenticated"})
	assert.Equal(t, http.StatusInternalServerError, code)
	assert.JSONEq(t, `{"error":"debrid service: not authenticated","errorCode":"DEBRID_ERROR","retryable":false}`, body)
}

// The routes redact the error before answering (#278): the code survives the redaction.
func TestFilePreviewsAnswer_RedactedKeepsTheCode(t *testing.T) {
	err := &FilePreviewsError{Reason: FileListTorrentError, Retryable: true,
		Message: `add magnet:?xt=urn:btih:abc&tr=https://tracker.example/announce?passkey=SECRET151 failed`}
	_, body := answer(t, logging.RedactError(err))
	assert.NotContains(t, body, "SECRET151")
	assert.Contains(t, body, `"errorCode":"TORRENT_ERROR"`)
	assert.Contains(t, body, `"retryable":true`)
}

// A magnet link that can't be read: an invalid release, not worth asking again.
func TestFilePreviewsAnswer_InvalidTorrent(t *testing.T) {
	cause := errors.New(`Get "https://tracker.example/dl/1.torrent?passkey=SECRET151": EOF`)
	code, body := answer(t, InvalidTorrentError(logging.RedactError(cause).Error(), cause))
	assert.Equal(t, http.StatusInternalServerError, code)
	assert.Contains(t, body, `"errorCode":"INVALID_TORRENT"`)
	assert.Contains(t, body, `"retryable":false`)
	assert.NotContains(t, body, "SECRET151")
}

// An error without a reason is answered as before.
func TestFilePreviewsAnswer_OtherErrorUnchanged(t *testing.T) {
	code, body := answer(t, errors.New("boom"))
	assert.Equal(t, http.StatusInternalServerError, code)
	assert.JSONEq(t, `{"error":"boom"}`, body)
}
