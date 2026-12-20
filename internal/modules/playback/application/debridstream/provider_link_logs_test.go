package debridstream

// Regression for #79: a manually picked release's provider link (an addon's playback URL, which
// can hold the user's private addon config) must not reach the logs or the status messages.

import (
	"bytes"
	"context"
	debrid "seanime/internal/modules/debrid/contracts"
	extbank "seanime/internal/modules/extensions/application/bank"
	extension "seanime/internal/modules/extensions/contracts"
	itorrent "seanime/internal/torrents/torrent"
	"seanime/internal/util"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const fakeAddonSecret = "FAKE-ADDON-SECRET-1234"

// syncBuffer is a bytes.Buffer safe for the logger's concurrent writes.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// captureLogs points the repository's logger at a buffer, at the most verbose level.
func captureLogs(repo *Repository) *syncBuffer {
	buf := &syncBuffer{}
	logger := zerolog.New(buf).Level(zerolog.TraceLevel)
	repo.logger = &logger
	return buf
}

func secretLink(hash string) string {
	return "https://addon.invalid/" + fakeAddonSecret + "/playback/" + hash
}

func TestManualSelection_ProviderLinkNotLogged(t *testing.T) {
	fastPendingFiles(t, 5*time.Second)
	provider := &pendingProvider{
		waitProvider: waitProvider{ready: map[string]bool{"nia": true}},
		files:        map[string][]*debrid.TorrentItemFile{"nia": {torboxFile(niaMeGusta+"/"+niaMeGusta+".mkv", 0)}},
	}
	repo, ws, _ := newSessionTestRepo(t, provider)
	logs := captureLogs(repo)

	opts := manualStart("nia", niaMeGusta, nil)
	opts.Torrent.Link = secretLink("nia")
	require.NoError(t, repo.StartStream(context.Background(), opts))
	linkPayload(t, ws)

	assert.Contains(t, logs.String(), "Analyzing torrent", "the analysis is still logged")
	assert.Contains(t, logs.String(), niaMeGusta, "the release is named instead")
	assert.NotContains(t, logs.String(), fakeAddonSecret)
}

// A release whose magnet must be asked to its provider, and the provider is gone: the error
// shown to the user and logged names the release, not the link.
func TestManualSelection_MagnetErrorDoesNotShowProviderLink(t *testing.T) {
	provider := &waitProvider{ready: map[string]bool{"nia": true}}
	repo, ws, _ := newSessionTestRepo(t, provider)
	repo.torrentRepository = itorrent.NewRepository(&itorrent.NewRepositoryOptions{
		Logger:           util.NewLogger(),
		ExtensionBankRef: util.NewRef[extension.UnifiedBank](extbank.NewStandalone()),
	})
	logs := captureLogs(repo)

	opts := manualStart("nia", niaMeGusta, nil)
	opts.Torrent.MagnetLink = "" // only the provider's link
	opts.Torrent.Link = secretLink("nia")
	opts.Torrent.Provider = "missing-provider"
	err := repo.StartStream(context.Background(), opts)
	require.Error(t, err)

	assert.Contains(t, err.Error(), niaMeGusta)
	assert.NotContains(t, err.Error(), fakeAddonSecret)
	assert.NotContains(t, logs.String(), fakeAddonSecret)
	for _, m := range streamMessages(ws) {
		assert.NotContains(t, m, fakeAddonSecret)
	}
}
