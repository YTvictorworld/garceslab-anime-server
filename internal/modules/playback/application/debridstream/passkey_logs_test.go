package debridstream

// #278: a release from a private tracker carries the user's passkey in its magnet link (the
// trackers) and in the search plugin's errors (its download URL); neither reaches the log.

import (
	"context"
	"errors"
	"fmt"
	debrid "seanime/internal/modules/debrid/contracts"
	extbank "seanime/internal/modules/extensions/application/bank"
	extension "seanime/internal/modules/extensions/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/testmocks"
	itorrent "seanime/internal/torrents/torrent"
	"seanime/internal/util"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const fakePasskey = "FAKEPASSKEY278"

func passkeyMagnet(hash string) string {
	return "magnet:?xt=urn:btih:" + hash + "&dn=Show&tr=https%3A%2F%2Ftracker.example%2F" + fakePasskey + "%2Fannounce"
}

// infoErrorProvider fails to read a release's file list.
type infoErrorProvider struct{ fakeDebridProvider }

func (p *infoErrorProvider) GetTorrentInfo(debrid.GetTorrentInfoOptions) (*debrid.TorrentInfo, error) {
	return nil, errors.New("the service is busy")
}

func TestFilePreviewsNeverLogTheMagnetPasskey(t *testing.T) {
	repo, _, _ := newSessionTestRepo(t, &infoErrorProvider{})
	logs := captureLogs(repo)

	_, err := repo.GetTorrentFilePreviewsFromManualSelection(&GetTorrentFilePreviewsOptions{
		Torrent: &hibiketorrent.AnimeTorrent{Name: niaMeGusta, InfoHash: "nia"},
		Magnet:  passkeyMagnet("nia"),
		Media:   testmocks.NewBaseAnime(1, "Show 1"),
	})
	require.Error(t, err)
	assert.Contains(t, logs.String(), "Error adding torrent", "the failure is still logged")
	assert.Contains(t, logs.String(), "nia", "the release is named by its hash")
	assert.NotContains(t, logs.String(), fakePasskey, "the log shows the passkey")
}

// passkeyErrorProvider is a search plugin whose magnet lookup fails with its tracker's download
// URL, which holds the passkey.
type passkeyErrorProvider struct{ hibiketorrent.AnimeProvider }

func (passkeyErrorProvider) GetTorrentMagnetLink(*hibiketorrent.AnimeTorrent) (string, error) {
	return "", fmt.Errorf(`Get "https://tracker.example/download/1.torrent?passkey=%s": EOF`, fakePasskey)
}

func (passkeyErrorProvider) GetSettings() hibiketorrent.AnimeProviderSettings {
	return hibiketorrent.AnimeProviderSettings{Type: hibiketorrent.AnimeProviderTypeMain}
}

func TestSearchPluginErrorNeverLogsThePasskey(t *testing.T) {
	provider := &waitProvider{ready: map[string]bool{"nia": true}}
	repo, ws, _ := newSessionTestRepo(t, provider)
	var bank extension.UnifiedBank = extbank.NewStandalone()
	bank.Set("private-tracker", extension.NewAnimeTorrentProviderExtension(
		&extension.Extension{ID: "private-tracker", Type: extension.TypeAnimeTorrentProvider}, passkeyErrorProvider{}))
	repo.torrentRepository = itorrent.NewRepository(&itorrent.NewRepositoryOptions{
		Logger:           util.NewLogger(),
		ExtensionBankRef: util.NewRef(bank),
	})
	logs := captureLogs(repo)

	opts := manualStart("nia", niaMeGusta, nil)
	opts.Torrent.MagnetLink = ""
	opts.Torrent.Link = ""
	opts.Torrent.Provider = "private-tracker"
	err := repo.StartStream(context.Background(), opts)
	require.Error(t, err)

	assert.Contains(t, logs.String(), "Error scraping magnet link", "the failure is still logged")
	assert.NotContains(t, logs.String(), fakePasskey, "the log shows the passkey")
	assert.NotContains(t, err.Error(), fakePasskey)
	for _, m := range streamMessages(ws) {
		assert.NotContains(t, m, fakePasskey)
	}
}
