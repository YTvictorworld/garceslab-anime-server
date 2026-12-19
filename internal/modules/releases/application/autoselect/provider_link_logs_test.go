package autoselect

// Regression for #79: a release's provider link (an addon's playback URL, which can hold the
// user's private addon config) must not reach the logs while auto-select checks it.

import (
	"bytes"
	"context"
	"errors"
	extension "seanime/internal/modules/extensions/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"testing"

	"github.com/anacrolix/torrent"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const fakeAddonSecret = "FAKE-ADDON-SECRET-1234"

type magnetErrorProvider struct{ *TestSearchProvider }

func (p *magnetErrorProvider) GetTorrentMagnetLink(*hibiketorrent.AnimeTorrent) (string, error) {
	return "", errors.New("provider unreachable")
}

type failingTorrentClient struct{}

func (failingTorrentClient) AddTorrent(context.Context, string) (*torrent.Torrent, error) {
	return nil, errors.New("could not add")
}

func (failingTorrentClient) RemoveTorrent(string) error { return nil }

func TestSelectFileFromTorrentClient_ProviderLinkNotLogged(t *testing.T) {
	const name = "Nia Liston The Merciless Maiden S01E09 1080p"
	newTorrent := func() *hibiketorrent.AnimeTorrent {
		return &hibiketorrent.AnimeTorrent{
			Name:       name,
			InfoHash:   "nia",
			MagnetLink: "magnet:?xt=urn:btih:nia",
			Link:       "https://addon.invalid/" + fakeAddonSecret + "/playback/nia",
		}
	}
	providerExt := func(p hibiketorrent.AnimeProvider) extension.AnimeTorrentProviderExtension {
		return extension.NewAnimeTorrentProviderExtension(&extension.Extension{ID: "addon", Type: extension.TypeAnimeTorrentProvider}, p)
	}

	cases := map[string]extension.AnimeTorrentProviderExtension{
		"magnet error":      providerExt(&magnetErrorProvider{&TestSearchProvider{}}),
		"add torrent error": providerExt(&TestSearchProvider{}),
	}
	for label, ext := range cases {
		t.Run(label, func(t *testing.T) {
			var logs bytes.Buffer
			logger := zerolog.New(&logs).Level(zerolog.TraceLevel)
			s := &AutoSelect{logger: &logger}

			_, err := s.selectFileFromTorrentClient(context.Background(), createTestMedia(t), 1, newTorrent(), ext, failingTorrentClient{})
			require.Error(t, err)

			assert.Contains(t, logs.String(), name, "the release is named instead")
			assert.NotContains(t, logs.String(), fakeAddonSecret)
		})
	}
}

// passkeyMagnetErrorProvider fails its magnet lookup with its private tracker's download URL,
// which holds the passkey.
type passkeyMagnetErrorProvider struct{ *TestSearchProvider }

func (p *passkeyMagnetErrorProvider) GetTorrentMagnetLink(*hibiketorrent.AnimeTorrent) (string, error) {
	return "", errors.New(`Get "https://tracker.example/download/1.torrent?passkey=FAKEPASSKEY278": EOF`)
}

// #278: the search plugin's magnet error is redacted before it is logged, for the torrent client
// and for the debrid service.
func TestMagnetErrorNeverLogsThePasskey(t *testing.T) {
	ext := extension.NewAnimeTorrentProviderExtension(&extension.Extension{ID: "tracker", Type: extension.TypeAnimeTorrentProvider},
		&passkeyMagnetErrorProvider{&TestSearchProvider{}})
	tr := &hibiketorrent.AnimeTorrent{Name: "Show 09", InfoHash: "abc"}

	for name, run := range map[string]func(s *AutoSelect) error{
		"torrent client": func(s *AutoSelect) error {
			_, err := s.selectFileFromTorrentClient(context.Background(), createTestMedia(t), 1, tr, ext, failingTorrentClient{})
			return err
		},
		"debrid": func(s *AutoSelect) error {
			_, err := s.selectFileFromDebrid(context.Background(), createTestMedia(t), 1, tr, ext, nil)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			logger := zerolog.New(&logs).Level(zerolog.TraceLevel)
			s := &AutoSelect{logger: &logger}
			require.Error(t, run(s))
			assert.Contains(t, logs.String(), "Error scraping magnet link", "the failure is still logged")
			assert.NotContains(t, logs.String(), "FAKEPASSKEY278")
		})
	}
}
