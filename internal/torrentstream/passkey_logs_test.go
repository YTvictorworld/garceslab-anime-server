package torrentstream

import (
	"bytes"
	"context"
	"fmt"
	"seanime/internal/modules/catalog/contracts/anilist"
	extbank "seanime/internal/modules/extensions/application/bank"
	extension "seanime/internal/modules/extensions/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	itorrent "seanime/internal/torrents/torrent"
	"seanime/internal/util"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const fakePasskey = "FAKEPASSKEY278"

// passkeyErrorProvider is a search plugin whose magnet lookup fails with its private tracker's
// download URL, which holds the passkey.
type passkeyErrorProvider struct{ hibiketorrent.AnimeProvider }

func (passkeyErrorProvider) GetTorrentMagnetLink(*hibiketorrent.AnimeTorrent) (string, error) {
	return "", fmt.Errorf(`Get "https://tracker.example/download/1.torrent?passkey=%s": EOF`, fakePasskey)
}

// #278: the search plugin's error is redacted before it is logged.
func TestManualSelection_SearchPluginErrorNeverLogsThePasskey(t *testing.T) {
	var logs bytes.Buffer
	logger := zerolog.New(&logs).Level(zerolog.TraceLevel)
	var bank extension.UnifiedBank = extbank.NewStandalone()
	bank.Set("private-tracker", extension.NewAnimeTorrentProviderExtension(
		&extension.Extension{ID: "private-tracker", Type: extension.TypeAnimeTorrentProvider}, passkeyErrorProvider{}))
	repo := &Repository{
		logger: &logger,
		torrentRepository: itorrent.NewRepository(&itorrent.NewRepositoryOptions{
			Logger:           util.NewLogger(),
			ExtensionBankRef: util.NewRef(bank),
		}),
	}
	tr := &hibiketorrent.AnimeTorrent{Name: "Show 09", Provider: "private-tracker"}

	_, err := repo.findBestTorrentFromManualSelection(context.Background(), tr, &anilist.CompleteAnime{ID: 1}, "9", nil)
	require.Error(t, err)
	assert.Contains(t, logs.String(), "Error scraping magnet link", "the failure is still logged")
	assert.NotContains(t, logs.String(), fakePasskey)
	assert.NotContains(t, err.Error(), fakePasskey)
}
