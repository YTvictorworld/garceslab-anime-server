package torbox

// Tests for uncached releases whose file list TorBox can't read before they are added
// (debrid/pending_files.go): the swarm lookup's failure is marked, and an added torrent's files
// are listed from the account with the same IDs as a cached list.

import (
	"context"
	"errors"
	"fmt"
	debrid "seanime/internal/modules/debrid/contracts"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Regression: the swarm lookup for a fresh release fails ("Could not download full metadata
// for the torrent within the alloted timeout"); the error says the file list isn't available
// yet, so the stream start adds the release instead of giving up.
func TestGetTorrentInfo_SwarmFailureIsFileListUnavailable(t *testing.T) {
	f := &fakeFileListTorBox{cache: map[string]cachedItem{}, swarm: map[string]cachedItem{}}
	tb := newFileListTorBox(t, f)

	_, err := tb.GetTorrentInfo(debrid.GetTorrentInfoOptions{InfoHash: "8355aaa"})
	require.Error(t, err)
	assert.ErrorIs(t, err, debrid.ErrFileListUnavailable)
	assert.Contains(t, err.Error(), "not found", "TorBox's reason is kept")
}

// torrentinfo can answer "success" without files (it found only the trackers): not a usable
// list either.
func TestGetTorrentInfo_SwarmWithoutFilesIsFileListUnavailable(t *testing.T) {
	f := &fakeFileListTorBox{
		cache: map[string]cachedItem{},
		swarm: map[string]cachedItem{"bbb": {Name: "", Hash: "bbb"}},
	}
	tb := newFileListTorBox(t, f)

	_, err := tb.GetTorrentInfo(debrid.GetTorrentInfoOptions{InfoHash: "bbb"})
	require.Error(t, err)
	assert.ErrorIs(t, err, debrid.ErrFileListUnavailable)
}

func TestSwarmUnavailable_KeepsAuthAndRateLimit(t *testing.T) {
	assert.NoError(t, swarmUnavailable(nil))
	assert.NotErrorIs(t, swarmUnavailable(debrid.ErrNotAuthenticated), debrid.ErrFileListUnavailable)
	assert.NotErrorIs(t, swarmUnavailable(fmt.Errorf("code 429: %w", debrid.ErrRateLimited)), debrid.ErrFileListUnavailable)
	err := swarmUnavailable(fmt.Errorf("torbox: torrent info timed out after 10s: %w", context.DeadlineExceeded))
	assert.ErrorIs(t, err, debrid.ErrFileListUnavailable)
	assert.Contains(t, err.Error(), "timed out after 10s")
	// #151 review: TorBox's own failure answer is "not available yet"; an HTTP error or another
	// failure is not, and 401/403 say "not authenticated".
	assert.ErrorIs(t, swarmUnavailable(fmt.Errorf("torbox: Failed to get torrent info: %w", &apiFailure{detail: "not found"})), debrid.ErrFileListUnavailable)
	assert.NotErrorIs(t, swarmUnavailable(&statusError{code: 503}), debrid.ErrFileListUnavailable)
	assert.NotErrorIs(t, swarmUnavailable(errors.New("torbox: request failed: dial tcp: connection refused")), debrid.ErrFileListUnavailable)
	assert.ErrorIs(t, swarmUnavailable(&statusError{code: 401}), debrid.ErrNotAuthenticated)
	assert.ErrorIs(t, swarmUnavailable(&statusError{code: 403}), debrid.ErrNotAuthenticated)
}

func TestTorBoxIsAddedTorrentFileLister(t *testing.T) {
	var p debrid.Provider = &TorBox{}
	_, ok := p.(debrid.AddedTorrentFileLister)
	assert.True(t, ok)
}

// An added torrent's files come from the account with the same IDs (paths) as a cached list,
// so the stream link maps the chosen file by path; while TorBox fetches the metadata the list
// is empty.
func TestAddedTorrentFiles(t *testing.T) {
	f := &fakeFileListTorBox{
		cache:   map[string]cachedItem{},
		account: &Torrent{ID: 7, Hash: "ccc", Name: "Show S01", DownloadState: "metaDL"},
	}
	tb := newFileListTorBox(t, f)

	info, err := tb.AddedTorrentFiles("7")
	require.NoError(t, err)
	assert.Empty(t, info.Files, "metadata not fetched yet")

	f.mu.Lock()
	f.account = &Torrent{ID: 7, Hash: "ccc", Name: "Show S01", DownloadState: "downloading", Files: []*File{
		{ID: 41, Name: "Show S01/Show - 09.mkv", Size: 120, ShortName: "Show - 09.mkv"},
		{ID: 40, Name: "Show S01/Show - 08.mkv", Size: 110, ShortName: "Show - 08.mkv"},
	}}
	f.mu.Unlock()

	info, err = tb.AddedTorrentFiles("7")
	require.NoError(t, err)
	require.Len(t, info.Files, 2)
	assert.Equal(t, "Show S01/Show - 09.mkv", info.Files[0].ID)
	assert.Equal(t, "/Show S01/Show - 09.mkv", info.Files[0].Path)
	assert.Equal(t, "Show - 09.mkv", info.Files[0].Name)
	assert.EqualValues(t, 120, info.Files[0].Size)

	// Remembered for the hash: GetTorrentInfo answers without the swarm.
	again, err := tb.GetTorrentInfo(debrid.GetTorrentInfoOptions{InfoHash: "ccc"})
	require.NoError(t, err)
	assert.Len(t, again.Files, 2)
	assert.Zero(t, f.count("/torrents/torrentinfo"))
}

// While TorBox downloads an uncached torrent it lists no files (`files: null`) but tells the
// state, the done fraction and the seeders: the stream start's stall cutoff reads them.
func TestAddedTorrentStatusTellsTheDownloadProgress(t *testing.T) {
	var p debrid.Provider = &TorBox{}
	_, ok := p.(debrid.AddedTorrentStatusReader)
	require.True(t, ok)

	f := &fakeFileListTorBox{
		cache:   map[string]cachedItem{},
		account: &Torrent{ID: 7, Hash: "ccc", Name: "Show S01", Size: 1000, DownloadState: "downloading", Progress: 0.375, Seeds: 4, Peers: 9, DownloadSpeed: 2048.5},
	}
	tb := newFileListTorBox(t, f)

	status, err := tb.AddedTorrentStatus("7")
	require.NoError(t, err)
	assert.Empty(t, status.Info.Files, "no files while downloading")
	assert.Equal(t, "downloading", status.State)
	assert.InDelta(t, 0.375, status.Done, 1e-9)
	assert.EqualValues(t, 375, status.DownloadedBytes)
	assert.Equal(t, 4, status.Seeders)
	assert.Equal(t, 9, status.Peers)
	assert.EqualValues(t, 2048, status.DownloadSpeed)
}
