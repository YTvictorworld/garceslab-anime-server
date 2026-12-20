package torrentstream

// #151: the file chooser said "No files found inside this release" for every failed file list.
// The torrent stream's file list now fails with its reason (playback.FilePreviewsError).

import (
	"context"
	"errors"
	"fmt"
	"seanime/internal/modules/catalog/contracts/anilist"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	playbackcontracts "seanime/internal/modules/playback/contracts"
	"seanime/internal/util"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func requirePreviewsError(t *testing.T, err error) *playbackcontracts.FilePreviewsError {
	t.Helper()
	require.Error(t, err)
	fpErr, ok := errors.AsType[*playbackcontracts.FilePreviewsError](err)
	require.True(t, ok, "the error carries its reason: %v", err)
	return fpErr
}

// (a) The peers didn't send the torrent's metadata in time: the list isn't available yet; a
// stream start would wait for the same list, so the release can't be started without a file.
func TestFilePreviews_MetadataTimeoutIsPending(t *testing.T) {
	err := filePreviewsError(fmt.Errorf("adding: %w", errTorrentInfoTimeout))
	fpErr := requirePreviewsError(t, err)
	assert.Equal(t, playbackcontracts.FileListPending, fpErr.Reason)
	assert.True(t, fpErr.Retryable)
	assert.False(t, fpErr.CanStartWithoutFile)
	assert.ErrorIs(t, err, errTorrentInfoTimeout)
	assert.Equal(t, fileListTimeoutMessage, err.Error())

	// The file chooser's own, shorter wait (previewMetadataTimeout) ends the same way.
	fpErr = requirePreviewsError(t, filePreviewsError(context.DeadlineExceeded))
	assert.Equal(t, playbackcontracts.FileListPending, fpErr.Reason)
}

// The file chooser's wait ends before the TV app's request timeout (45 s).
func TestFilePreviews_WaitIsShorterThanTheTVTimeout(t *testing.T) {
	assert.Less(t, previewMetadataTimeout, 45*time.Second)
}

// (c) The torrent client failed (here: not started).
func TestFilePreviews_TorrentClientFailureIsATorrentError(t *testing.T) {
	repo := &Repository{logger: util.NewLogger(), client: &Client{}}
	_, err := repo.GetTorrentFilePreviewsFromManualSelection(&GetTorrentFilePreviewsOptions{
		Torrent: &hibiketorrent.AnimeTorrent{Name: "Show (Batch)", InfoHash: "batch"},
		Magnet:  "magnet:?xt=urn:btih:batch",
		Media:   &anilist.BaseAnime{},
	})
	fpErr := requirePreviewsError(t, err)
	assert.Equal(t, playbackcontracts.FileListTorrentError, fpErr.Reason)
	assert.True(t, fpErr.Retryable)
	assert.Equal(t, "torrent client is not initialized", err.Error())
}

// (c) A request without a torrent: an invalid release, not worth asking again.
func TestFilePreviews_MissingTorrentIsInvalid(t *testing.T) {
	repo := &Repository{logger: util.NewLogger(), client: &Client{}}
	_, err := repo.GetTorrentFilePreviewsFromManualSelection(&GetTorrentFilePreviewsOptions{Media: &anilist.BaseAnime{}})
	fpErr := requirePreviewsError(t, err)
	assert.Equal(t, playbackcontracts.FileListInvalidTorrent, fpErr.Reason)
	assert.False(t, fpErr.Retryable)
}
