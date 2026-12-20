package debridstream

// #151: the file chooser said "No files found inside this release" for every failed file list,
// also for a release the debrid service has no cache for yet, which can still be played. The
// file list now fails with its reason (playback.FilePreviewsError), and an empty list is an
// empty list. Fake providers that answer the way TorBox does, no debrid service.

import (
	"errors"
	"fmt"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	playback "seanime/internal/modules/playback/contracts"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// previewInfoProvider answers GetTorrentInfo with info or err.
type previewInfoProvider struct {
	fakeDebridProvider
	info *debrid.TorrentInfo
	err  error
}

func (p *previewInfoProvider) GetTorrentInfo(debrid.GetTorrentInfoOptions) (*debrid.TorrentInfo, error) {
	return p.info, p.err
}

// previewPendingProvider is previewInfoProvider for a service that lists an added torrent's files
// (TorBox): a release it has no cache for can be added and its file picked afterwards.
type previewPendingProvider struct{ previewInfoProvider }

func (p *previewPendingProvider) AddedTorrentFiles(string) (*debrid.TorrentInfo, error) {
	return &debrid.TorrentInfo{}, nil
}

// torboxNoFileList is how TorBox's adapter fails for a release it has no cache for and whose
// file list the swarm didn't send in time.
var torboxNoFileList = fmt.Errorf("torbox: no file list for the torrent yet: %w", debrid.ErrFileListUnavailable)

func previews(t *testing.T, provider debrid.Provider) ([]*FilePreview, error) {
	t.Helper()
	repo, _, _ := newSessionTestRepo(t, provider)
	return repo.GetTorrentFilePreviewsFromManualSelection(&GetTorrentFilePreviewsOptions{
		Torrent:       &hibiketorrent.AnimeTorrent{Name: "Show (Batch)", InfoHash: "batch"},
		Magnet:        "magnet:?xt=urn:btih:batch",
		EpisodeNumber: 1,
		Media:         &anilist.BaseAnime{},
	})
}

func requirePreviewsError(t *testing.T, err error) *playback.FilePreviewsError {
	t.Helper()
	require.Error(t, err)
	fpErr, ok := errors.AsType[*playback.FilePreviewsError](err)
	require.True(t, ok, "the error carries its reason: %v", err)
	assertNeutral(t, "the file list's error", err.Error())
	return fpErr
}

// (a) Before: "debrid service: no file list for the torrent yet: …" and the TV showed "No files
// found inside this release". Now the reason says the list isn't available yet and that the
// release can still be started without choosing a file.
func TestFilePreviews_NotCachedReleaseSaysItCanStartWithoutAFile(t *testing.T) {
	_, err := previews(t, &previewPendingProvider{previewInfoProvider{err: torboxNoFileList}})
	fpErr := requirePreviewsError(t, err)
	assert.Equal(t, playback.FileListPending, fpErr.Reason)
	assert.True(t, fpErr.CanStartWithoutFile)
	assert.True(t, fpErr.Retryable)
	assert.ErrorIs(t, err, debrid.ErrFileListUnavailable, "the provider's error is still wrapped")
	assert.Contains(t, err.Error(), "isn't cached at the debrid service yet")
	assert.Contains(t, err.Error(), "auto-select")
}

// (a) A service that can't list an added torrent's files: only asking again can help.
func TestFilePreviews_NotCachedReleaseWithoutPendingFilesSaysTryAgain(t *testing.T) {
	_, err := previews(t, &previewInfoProvider{err: torboxNoFileList})
	fpErr := requirePreviewsError(t, err)
	assert.Equal(t, playback.FileListPending, fpErr.Reason)
	assert.False(t, fpErr.CanStartWithoutFile)
	assert.True(t, fpErr.Retryable)
	assert.NotContains(t, err.Error(), "auto-select")
	assert.Contains(t, err.Error(), "Try again")
}

// (b) A release that holds no video file is an empty list, answered as [] (it was nil, which
// the API left out of the answer), not an error.
func TestFilePreviews_NoVideoFileIsAnEmptyList(t *testing.T) {
	got, err := previews(t, &previewInfoProvider{info: &debrid.TorrentInfo{Files: []*debrid.TorrentItemFile{
		{ID: "1", Name: "readme.txt", Path: "Show/readme.txt"},
		{ID: "2", Name: "cover.jpg", Path: "Show/cover.jpg"},
	}}})
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Empty(t, got)
}

// The files of a cached release are still listed as before.
func TestFilePreviews_CachedReleaseListsItsFiles(t *testing.T) {
	got, err := previews(t, &previewInfoProvider{info: &debrid.TorrentInfo{Files: []*debrid.TorrentItemFile{
		{ID: "1", Name: "Show - 01.mkv", Path: "Show/Show - 01.mkv"},
		{ID: "2", Name: "Show - 02.mkv", Path: "Show/Show - 02.mkv"},
	}}})
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "1", got[0].FileId)
	assert.Equal(t, 1, got[0].EpisodeNumber)
}

// (c) The service is down: a debrid error, worth asking again, without the service's name.
func TestFilePreviews_ServiceFailureIsADebridError(t *testing.T) {
	_, err := previews(t, &previewInfoProvider{err: errors.New(`torbox: Failed to check cache: Get "https://api.torbox.app/v1/api/torrents/checkcached": EOF`)})
	fpErr := requirePreviewsError(t, err)
	assert.Equal(t, playback.FileListDebridError, fpErr.Reason)
	assert.True(t, fpErr.Retryable)
	assert.False(t, fpErr.CanStartWithoutFile)
	assert.Equal(t, `debrid service: Failed to check cache: Get "(link)": EOF`, err.Error())
}

// (c) Not signed in, or no service set up: asking again won't help until the settings change.
func TestFilePreviews_SignInFailureIsNotRetryable(t *testing.T) {
	for _, cause := range []error{
		fmt.Errorf("torbox: %w", debrid.ErrNotAuthenticated),
		fmt.Errorf("torbox: %w", debrid.ErrFailedToAuthenticate),
	} {
		_, err := previews(t, &previewInfoProvider{err: cause})
		fpErr := requirePreviewsError(t, err)
		assert.Equal(t, playback.FileListDebridError, fpErr.Reason, "%v", cause)
		assert.False(t, fpErr.Retryable, "%v", cause)
	}

	fpErr := requirePreviewsError(t, filePreviewsError(ErrProviderNotSet, false))
	assert.Equal(t, playback.FileListDebridError, fpErr.Reason)
	assert.False(t, fpErr.Retryable)
}

// (c) A request without a torrent: an invalid release, not worth asking again.
func TestFilePreviews_MissingTorrentIsInvalid(t *testing.T) {
	repo, _, _ := newSessionTestRepo(t, &previewInfoProvider{})
	_, err := repo.GetTorrentFilePreviewsFromManualSelection(&GetTorrentFilePreviewsOptions{Media: &anilist.BaseAnime{}})
	fpErr := requirePreviewsError(t, err)
	assert.Equal(t, playback.FileListInvalidTorrent, fpErr.Reason)
	assert.False(t, fpErr.Retryable)
}
