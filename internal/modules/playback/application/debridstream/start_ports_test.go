package debridstream

import (
	"context"
	"errors"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/playback/domain"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The ports of the start on a TorBox-like provider: the file list read from the account is
// pending until the service has the metadata, then ready; the link comes from the provider.
func TestStartPortsOnTheProvider(t *testing.T) {
	provider := &pendingProvider{
		waitProvider: waitProvider{ready: map[string]bool{"pk": true}},
		files:        map[string][]*debrid.TorrentItemFile{"pk": {torboxFile("Show/Show - 01.mkv", 0), torboxFile("Show/Show - 02.mkv", 1)}},
		after:        1,
	}
	repo, _, _ := newSessionTestRepo(t, provider)
	ports := repo.startPortsFor(provider)
	require.NotNil(t, ports.metadata)

	files, err := ports.metadata.AddedFiles("item-pk")
	require.NoError(t, err)
	assert.False(t, files.Ready, "the service is still fetching the metadata")
	files, err = ports.metadata.AddedFiles("item-pk")
	require.NoError(t, err)
	assert.True(t, files.Ready)
	assert.Len(t, files.Info.Files, 2)
	_, err = ports.metadata.AddedFiles("item-other")
	assert.Error(t, err)

	idx := 1
	fileId, path, err := ports.files.PickFile(files.Info, &hibiketorrent.AnimeTorrent{Name: "Show", InfoHash: "pk"}, nil, 2, &idx)
	require.NoError(t, err)
	assert.Equal(t, "Show/Show - 02.mkv", fileId)
	assert.Equal(t, "/Show/Show - 02.mkv", path)

	link, err := ports.links.StreamLink(context.Background(), "item-pk", fileId, make(chan debrid.TorrentItem, 1))
	require.NoError(t, err)
	assert.Equal(t, "https://cdn.invalid/item-pk/episode.mkv", link)
	assert.Equal(t, fileId, provider.streamedFile("item-pk"))

	// A service that can't list an added torrent's files has no metadata port.
	assert.Nil(t, repo.startPortsFor(&noListerProvider{&waitProvider{}}).metadata)
}

// scriptedMetadata answers each read from its list (the last one repeats).
type scriptedMetadata struct {
	reads []func() (TorrentFiles, error)
	n     int
}

func (m *scriptedMetadata) AddedFiles(string) (TorrentFiles, error) {
	i := min(m.n, len(m.reads)-1)
	m.n++
	return m.reads[i]()
}

func TestWaitForAddedFiles(t *testing.T) {
	policy := domain.DefaultStartPolicy()
	policy.FilesPoll, policy.FilesLimit = time.Millisecond, 50*time.Millisecond
	info := &debrid.TorrentInfo{Files: []*debrid.TorrentItemFile{torboxFile("x.mkv", 0)}}
	pending := func() (TorrentFiles, error) { return TorrentFiles{}, nil }
	ready := func() (TorrentFiles, error) { return TorrentFiles{Ready: true, Info: info}, nil }
	failing := func() (TorrentFiles, error) { return TorrentFiles{}, errors.New("HTTP 502") }

	got, err := waitForAddedFiles(context.Background(), policy, &scriptedMetadata{reads: []func() (TorrentFiles, error){pending, failing, pending, ready}}, "id", nil)
	require.NoError(t, err)
	assert.Same(t, info, got)

	_, err = waitForAddedFiles(context.Background(), policy, &scriptedMetadata{reads: []func() (TorrentFiles, error){failing}}, "id", nil)
	assert.EqualError(t, err, "could not read the release's files: HTTP 502", "five failed reads in a row")

	_, err = waitForAddedFiles(context.Background(), policy, &scriptedMetadata{reads: []func() (TorrentFiles, error){pending}}, "id", nil)
	assert.EqualError(t, err, "the release's files were not found within 50ms (no one sharing it?)")

	_, err = waitForAddedFiles(context.Background(), policy, &scriptedMetadata{reads: []func() (TorrentFiles, error){failing, pending}}, "id", nil)
	assert.EqualError(t, err, "the release's files were not found within 50ms: HTTP 502")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = waitForAddedFiles(ctx, policy, &scriptedMetadata{reads: []func() (TorrentFiles, error){pending}}, "id", nil)
	assert.ErrorIs(t, err, context.Canceled)

	_, err = waitForAddedFiles(context.Background(), policy, nil, "id", nil)
	assert.EqualError(t, err, "the debrid service can't list the files of an added torrent")
}
