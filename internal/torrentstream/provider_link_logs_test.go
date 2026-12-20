package torrentstream

// Regression for #79: a manually picked release's provider link (an addon's playback URL, which
// can hold the user's private addon config) must not reach the logs or the error.

import (
	"bytes"
	"context"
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

func TestManualSelection_ProviderLinkNotLogged(t *testing.T) {
	const secret = "FAKE-ADDON-SECRET-1234"
	const name = "Nia Liston The Merciless Maiden S01E09 1080p"

	var logs bytes.Buffer
	logger := zerolog.New(&logs).Level(zerolog.TraceLevel)
	repo := &Repository{
		logger: &logger,
		torrentRepository: itorrent.NewRepository(&itorrent.NewRepositoryOptions{
			Logger:           util.NewLogger(),
			ExtensionBankRef: util.NewRef[extension.UnifiedBank](extbank.NewStandalone()),
		}),
	}
	// No magnet: it must be asked to the provider, which isn't installed, so the pick fails
	// right after the "Analyzing" log.
	tr := &hibiketorrent.AnimeTorrent{
		Name:     name,
		Provider: "missing-provider",
		Link:     "https://addon.invalid/" + secret + "/playback/nia",
	}

	_, err := repo.findBestTorrentFromManualSelection(context.Background(), tr, &anilist.CompleteAnime{ID: 1}, "9", nil)
	require.Error(t, err)

	assert.Contains(t, logs.String(), "Analyzing torrent", "the analysis is still logged")
	assert.Contains(t, logs.String(), name, "the release is named instead")
	assert.NotContains(t, logs.String(), secret)
	assert.NotContains(t, err.Error(), secret)
}
